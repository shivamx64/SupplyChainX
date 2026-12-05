package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/database"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/telemetry"
)

var (
	ErrNoClaim     = errors.New("no claimable stage")
	ErrStageLocked = errors.New("stage is not in a claimable state")
)

// Queue is the PostgreSQL-backed durable stage queue. A worker claims one stage
// at a time inside a transaction using FOR UPDATE SKIP LOCKED, so multiple
// workers never process the same row.
type Queue struct {
	store   *database.Store
	logger  *slog.Logger
	metrics *telemetry.Metrics
}

func NewQueue(store *database.Store, logger *slog.Logger, metrics *telemetry.Metrics) *Queue {
	return &Queue{store: store, logger: logger, metrics: metrics}
}

// Claim locks and marks the oldest pending stage as RUNNING. It returns
// ErrNoClaim when there is no work.
func (q *Queue) Claim(ctx context.Context) (database.Claim, error) {
	tx, err := q.store.Pool.Begin(ctx)
	if err != nil {
		return database.Claim{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	claim := database.Claim{}
	err = tx.QueryRow(ctx, `
		SELECT ss.id, ss.scan_id, ss.stage, ss.attempt, ss.max_attempts, ss.required
		FROM scan_stages ss
		JOIN scans s ON s.id = ss.scan_id
		WHERE ss.status = 'PENDING'
		  AND s.status IN ('PENDING', 'RUNNING')
		  AND s.cancel_requested_at IS NULL
		ORDER BY ss.position
		FOR UPDATE OF ss SKIP LOCKED
		LIMIT 1
	`).Scan(&claim.StageID, &claim.ScanID, &claim.Stage, &claim.Attempt, &claim.MaxAttempts, &claim.Required)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			if q.metrics != nil {
				q.metrics.StageClaimsTotal.WithLabelValues("empty").Inc()
			}
			return database.Claim{}, ErrNoClaim
		}
		return database.Claim{}, err
	}

	tag, err := tx.Exec(ctx, `
		UPDATE scans
		SET status = CASE WHEN status = 'PENDING' THEN 'RUNNING' ELSE status END,
		    started_at = COALESCE(started_at, now()),
		    current_stage = $2,
		    updated_at = now()
		WHERE id = $1
		  AND status IN ('PENDING', 'RUNNING')
		  AND cancel_requested_at IS NULL
	`, claim.ScanID, claim.Stage)
	if err != nil {
		return database.Claim{}, err
	}
	if tag.RowsAffected() == 0 {
		return database.Claim{}, ErrNoClaim
	}

	tag, err = tx.Exec(ctx, `
		UPDATE scan_stages
		SET status = 'RUNNING',
		    attempt = attempt + 1,
		    started_at = now(),
		    heartbeat_at = now(),
		    finished_at = NULL,
		    error_code = NULL,
		    error_message = NULL,
		    updated_at = now()
		WHERE id = $1 AND status = 'PENDING'
	`, claim.StageID)
	if err != nil {
		return database.Claim{}, err
	}
	if tag.RowsAffected() == 0 {
		return database.Claim{}, ErrStageLocked
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO scan_events (scan_id, stage, level, message)
		VALUES ($1, $2, 'info', 'stage claimed')
	`, claim.ScanID, claim.Stage); err != nil {
		return database.Claim{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return database.Claim{}, err
	}
	claim.Attempt++
	if q.metrics != nil {
		q.metrics.StageClaimsTotal.WithLabelValues("claimed").Inc()
	}
	return claim, nil
}

// Heartbeat extends the lease for a running stage.
func (q *Queue) Heartbeat(ctx context.Context, claim database.Claim) error {
	tag, err := q.store.Pool.Exec(ctx, `
		UPDATE scan_stages
		SET heartbeat_at = now(), updated_at = now()
		WHERE id = $1 AND status = 'RUNNING'
	`, claim.StageID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrStageLocked
	}
	return nil
}

// CompleteStage marks a stage successful and advances the scan. When no stages
// remain, the scan is finalized as COMPLETED, PARTIALLY_COMPLETED, or FAILED
// based on required-stage failures.
func (q *Queue) CompleteStage(ctx context.Context, claim database.Claim, metrics json.RawMessage) error {
	if len(metrics) == 0 {
		metrics = json.RawMessage(`{}`)
	}
	tx, err := q.store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	scanID, status, err := lockStage(ctx, tx, claim.StageID)
	if err != nil {
		return err
	}
	if scanID != claim.ScanID {
		return fmt.Errorf("stage %s does not belong to scan %s", claim.StageID, claim.ScanID)
	}
	if status != "RUNNING" {
		return ErrStageLocked
	}

	if _, err := tx.Exec(ctx, `
		UPDATE scan_stages
		SET status = 'SUCCEEDED',
		    finished_at = now(),
		    heartbeat_at = NULL,
		    metrics = $2::jsonb,
		    updated_at = now()
		WHERE id = $1
	`, claim.StageID, string(metrics)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO scan_events (scan_id, stage, level, message)
		VALUES ($1, $2, 'info', 'stage succeeded')
	`, claim.ScanID, claim.Stage); err != nil {
		return err
	}
	if err := advanceScan(ctx, tx, claim.ScanID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// FailStage records a failure. If the stage has attempts remaining it is
// returned to PENDING for a retry; otherwise it is failed permanently and the
// scan advances.
func (q *Queue) FailStage(ctx context.Context, claim database.Claim, code, message string) error {
	tx, err := q.store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	scanID, status, attempt, maxAttempts, err := lockStageAttempt(ctx, tx, claim.StageID)
	if err != nil {
		return err
	}
	if scanID != claim.ScanID {
		return fmt.Errorf("stage %s does not belong to scan %s", claim.StageID, claim.ScanID)
	}
	if status != "RUNNING" {
		return ErrStageLocked
	}

	retry := attempt < maxAttempts
	nextStatus := "FAILED"
	if retry {
		nextStatus = "PENDING"
	}
	if _, err := tx.Exec(ctx, `
		UPDATE scan_stages
		SET status = $2,
		    finished_at = CASE WHEN $2 = 'FAILED' THEN now() ELSE NULL END,
		    heartbeat_at = NULL,
		    error_code = $3,
		    error_message = $4,
		    updated_at = now()
		WHERE id = $1
	`, claim.StageID, nextStatus, code, message); err != nil {
		return err
	}

	level := "warn"
	event := "stage failed; retry scheduled"
	if !retry {
		level = "error"
		event = "stage failed permanently"
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO scan_events (scan_id, stage, level, message, metadata)
		VALUES ($1, $2, $3, $4, jsonb_build_object('error_code', $5::text))
	`, claim.ScanID, claim.Stage, level, event, code); err != nil {
		return err
	}
	if !retry {
		if err := advanceScan(ctx, tx, claim.ScanID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// SkipStage marks an optional stage skipped and advances the scan.
func (q *Queue) SkipStage(ctx context.Context, claim database.Claim, reason string) error {
	tx, err := q.store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	scanID, status, err := lockStage(ctx, tx, claim.StageID)
	if err != nil {
		return err
	}
	if scanID != claim.ScanID {
		return fmt.Errorf("stage %s does not belong to scan %s", claim.StageID, claim.ScanID)
	}
	if status != "RUNNING" {
		return ErrStageLocked
	}

	if _, err := tx.Exec(ctx, `
		UPDATE scan_stages
		SET status = 'SKIPPED',
		    finished_at = now(),
		    heartbeat_at = NULL,
		    error_message = $2,
		    updated_at = now()
		WHERE id = $1
	`, claim.StageID, reason); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO scan_events (scan_id, stage, level, message)
		VALUES ($1, $2, 'info', 'stage skipped')
	`, claim.ScanID, claim.Stage); err != nil {
		return err
	}
	if err := advanceScan(ctx, tx, claim.ScanID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RequeueStale returns stages whose worker stopped heartbeating to the queue.
// Stages that have exhausted their attempts are failed permanently.
func (q *Queue) RequeueStale(ctx context.Context, lease time.Duration) (int, error) {
	tx, err := q.store.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT id, scan_id, stage, attempt, max_attempts
		FROM scan_stages
		WHERE status = 'RUNNING'
		  AND heartbeat_at IS NOT NULL
		  AND heartbeat_at < now() - $1::interval
		ORDER BY heartbeat_at
		FOR UPDATE SKIP LOCKED
		LIMIT 100
	`, lease.String())
	if err != nil {
		return 0, err
	}
	type stale struct {
		id, scanID uuid.UUID
		stage      string
		attempt    int
		max        int
	}
	staleStages := make([]stale, 0)
	for rows.Next() {
		var s stale
		if err := rows.Scan(&s.id, &s.scanID, &s.stage, &s.attempt, &s.max); err != nil {
			rows.Close()
			return 0, err
		}
		staleStages = append(staleStages, s)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()

	requeued := 0
	for _, s := range staleStages {
		if s.attempt >= s.max {
			if _, err := tx.Exec(ctx, `
				UPDATE scan_stages
				SET status = 'FAILED', finished_at = now(), heartbeat_at = NULL,
				    error_code = 'LEASE_EXPIRED', error_message = 'worker lease expired',
				    updated_at = now()
				WHERE id = $1
			`, s.id); err != nil {
				return 0, err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO scan_events (scan_id, stage, level, message)
				VALUES ($1, $2, 'error', 'stage lease expired after final attempt')
			`, s.scanID, s.stage); err != nil {
				return 0, err
			}
			if err := advanceScan(ctx, tx, s.scanID); err != nil {
				return 0, err
			}
			continue
		}
		if _, err := tx.Exec(ctx, `
			UPDATE scan_stages
			SET status = 'PENDING', heartbeat_at = NULL, finished_at = NULL,
			    error_code = 'LEASE_EXPIRED', error_message = 'worker lease expired; requeued',
			    updated_at = now()
			WHERE id = $1
		`, s.id); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO scan_events (scan_id, stage, level, message)
			VALUES ($1, $2, 'warn', 'stage lease expired; requeued')
		`, s.scanID, s.stage); err != nil {
			return 0, err
		}
		requeued++
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	if requeued > 0 {
		q.logger.Warn("requeued stale stages", "count", requeued)
	}
	return requeued, nil
}

func lockStage(ctx context.Context, tx pgx.Tx, stageID any) (scanID uuid.UUID, status string, err error) {
	err = tx.QueryRow(ctx, `
		SELECT scan_id, status FROM scan_stages WHERE id = $1 FOR UPDATE
	`, stageID).Scan(&scanID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", database.ErrNotFound
	}
	return scanID, status, err
}

func lockStageAttempt(ctx context.Context, tx pgx.Tx, stageID any) (scanID uuid.UUID, status string, attempt, maxAttempts int, err error) {
	err = tx.QueryRow(ctx, `
		SELECT scan_id, status, attempt, max_attempts
		FROM scan_stages WHERE id = $1 FOR UPDATE
	`, stageID).Scan(&scanID, &status, &attempt, &maxAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", 0, 0, database.ErrNotFound
	}
	return scanID, status, attempt, maxAttempts, err
}

// advanceScan points the scan at the next pending stage, or finalizes it when
// no stages remain. It is a no-op for scans that are already terminal.
func advanceScan(ctx context.Context, tx pgx.Tx, scanID uuid.UUID) error {
	var nextStage string
	err := tx.QueryRow(ctx, `
		SELECT stage FROM scan_stages
		WHERE scan_id = $1 AND status = 'PENDING'
		ORDER BY position
		LIMIT 1
	`, scanID).Scan(&nextStage)
	if err == nil {
		_, err = tx.Exec(ctx, `
			UPDATE scans
			SET current_stage = $2, updated_at = now()
			WHERE id = $1 AND status IN ('PENDING', 'RUNNING')
		`, scanID, nextStage)
		return err
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	var requiredFailed, anyFailed int
	if err := tx.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE required AND status = 'FAILED'),
			COUNT(*) FILTER (WHERE status = 'FAILED')
		FROM scan_stages
		WHERE scan_id = $1
	`, scanID).Scan(&requiredFailed, &anyFailed); err != nil {
		return err
	}

	finalStatus := "COMPLETED"
	switch {
	case requiredFailed > 0:
		finalStatus = "FAILED"
	case anyFailed > 0:
		finalStatus = "PARTIALLY_COMPLETED"
	}
	if _, err := tx.Exec(ctx, `
		UPDATE scans
		SET status = $2, current_stage = 'COMPLETED', finished_at = now(), updated_at = now()
		WHERE id = $1 AND status IN ('PENDING', 'RUNNING')
	`, scanID, finalStatus); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO scan_events (scan_id, level, message)
		VALUES ($1, 'info', $2)
	`, scanID, "scan finished with status "+finalStatus)
	return err
}
