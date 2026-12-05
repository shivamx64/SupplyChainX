package database

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const scanSelectColumns = `
	id, repository_id, requested_by, status, current_stage, commit_sha, branch,
	scan_config, config_hash, idempotency_key, policy_bundle_version,
	started_at, finished_at, cancel_requested_at, error_code, error_message,
	summary, created_at, updated_at
`

func (s *Store) CreateScanWithStages(ctx context.Context, scan Scan, stages []ScanStage) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	config := scan.ScanConfig
	if len(config) == 0 {
		config = json.RawMessage(`{}`)
	}
	summary := scan.Summary
	if len(summary) == 0 {
		summary = json.RawMessage(`{}`)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO scans (
			id, repository_id, requested_by, status, current_stage, commit_sha,
			branch, scan_config, config_hash, idempotency_key, summary
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, $10, $11::jsonb)
	`, scan.ID, scan.RepositoryID, scan.RequestedBy, scan.Status, scan.CurrentStage,
		scan.CommitSHA, scan.Branch, string(config), scan.ConfigHash,
		scan.IdempotencyKey, string(summary))
	if err != nil {
		if isUniqueViolation(err) {
			return ErrDuplicate
		}
		return err
	}

	for _, stage := range stages {
		metrics := stage.Metrics
		if len(metrics) == 0 {
			metrics = json.RawMessage(`{}`)
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO scan_stages (
				id, scan_id, position, stage, status, attempt, max_attempts, required, metrics
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb)
		`, stage.ID, stage.ScanID, stage.Position, stage.Stage, stage.Status, stage.Attempt,
			stage.MaxAttempts, stage.Required, string(metrics))
		if err != nil {
			return err
		}
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO scan_events (scan_id, stage, level, message)
		VALUES ($1, $2, 'info', 'scan created')
	`, scan.ID, scan.CurrentStage)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func (s *Store) GetScan(ctx context.Context, ownerID, scanID uuid.UUID) (Scan, error) {
	scan, err := scanOne(ctx, s.Pool.QueryRow(ctx, `
		SELECT `+scanSelectColumns+`
		FROM scans
		WHERE id = $1 AND requested_by = $2
	`, scanID, ownerID))
	if err != nil {
		return Scan{}, err
	}
	stages, err := s.ListStages(ctx, scan.ID)
	if err != nil {
		return Scan{}, err
	}
	scan.Stages = stages
	return scan, nil
}

func (s *Store) GetScanByIdempotencyKey(ctx context.Context, ownerID uuid.UUID, key string) (Scan, error) {
	scan, err := scanOne(ctx, s.Pool.QueryRow(ctx, `
		SELECT `+scanSelectColumns+`
		FROM scans
		WHERE requested_by = $1 AND idempotency_key = $2
	`, ownerID, key))
	if err != nil {
		return Scan{}, err
	}
	stages, err := s.ListStages(ctx, scan.ID)
	if err != nil {
		return Scan{}, err
	}
	scan.Stages = stages
	return scan, nil
}

func (s *Store) ListScans(ctx context.Context, ownerID uuid.UUID, limit, offset int, repositoryID *uuid.UUID, status *string) ([]Scan, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT `+scanSelectColumns+`
		FROM scans
		WHERE requested_by = $1
		  AND ($2::uuid IS NULL OR repository_id = $2)
		  AND ($3::text IS NULL OR status = $3)
		ORDER BY created_at DESC
		LIMIT $4 OFFSET $5
	`, ownerID, repositoryID, status, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	scans := make([]Scan, 0)
	for rows.Next() {
		scan, err := scanOne(ctx, rows)
		if err != nil {
			return nil, err
		}
		scans = append(scans, scan)
	}
	return scans, rows.Err()
}

func (s *Store) ListStages(ctx context.Context, scanID uuid.UUID) ([]ScanStage, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id, scan_id, position, stage, status, attempt, max_attempts, required,
		       started_at, finished_at, heartbeat_at, error_code, error_message,
		       metrics, created_at, updated_at
		FROM scan_stages
		WHERE scan_id = $1
		ORDER BY position
	`, scanID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	stages := make([]ScanStage, 0)
	for rows.Next() {
		var stage ScanStage
		var metrics []byte
		if err := rows.Scan(
			&stage.ID, &stage.ScanID, &stage.Position, &stage.Stage, &stage.Status, &stage.Attempt,
			&stage.MaxAttempts, &stage.Required, &stage.StartedAt, &stage.FinishedAt,
			&stage.HeartbeatAt, &stage.ErrorCode, &stage.ErrorMessage, &metrics,
			&stage.CreatedAt, &stage.UpdatedAt,
		); err != nil {
			return nil, err
		}
		stage.Metrics = json.RawMessage(metrics)
		stages = append(stages, stage)
	}
	return stages, rows.Err()
}

// CancelScan transitions a pending/running scan to CANCELLED and cancels all
// non-terminal stages. The scan row is locked to make the transition atomic.
func (s *Store) CancelScan(ctx context.Context, ownerID, scanID uuid.UUID) (Scan, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Scan{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status string
	if err := tx.QueryRow(ctx, `
		SELECT status FROM scans
		WHERE id = $1 AND requested_by = $2
		FOR UPDATE
	`, scanID, ownerID).Scan(&status); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Scan{}, ErrNotFound
		}
		return Scan{}, err
	}
	if isTerminalScanStatus(status) {
		return Scan{}, ErrInvalidState
	}

	if _, err := tx.Exec(ctx, `
		UPDATE scans
		SET status = 'CANCELLED', cancel_requested_at = now(), finished_at = now(), updated_at = now()
		WHERE id = $1
	`, scanID); err != nil {
		return Scan{}, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE scan_stages
		SET status = 'CANCELLED', finished_at = now(), updated_at = now()
		WHERE scan_id = $1 AND status IN ('PENDING', 'RUNNING')
	`, scanID); err != nil {
		return Scan{}, err
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO scan_events (scan_id, level, message)
		VALUES ($1, 'info', 'scan cancelled by user')
	`, scanID); err != nil {
		return Scan{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Scan{}, err
	}
	return s.GetScan(ctx, ownerID, scanID)
}

func (s *Store) InsertScanEvent(ctx context.Context, scanID uuid.UUID, stage *string, level, message string, metadata json.RawMessage) error {
	if len(metadata) == 0 {
		metadata = json.RawMessage(`{}`)
	}
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO scan_events (scan_id, stage, level, message, metadata)
		VALUES ($1, $2, $3, $4, $5::jsonb)
	`, scanID, stage, level, message, string(metadata))
	return err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanOne(ctx context.Context, row rowScanner) (Scan, error) {
	scan := Scan{}
	var config, summary []byte
	err := row.Scan(
		&scan.ID, &scan.RepositoryID, &scan.RequestedBy, &scan.Status, &scan.CurrentStage,
		&scan.CommitSHA, &scan.Branch, &config, &scan.ConfigHash, &scan.IdempotencyKey,
		&scan.PolicyBundleVersion, &scan.StartedAt, &scan.FinishedAt,
		&scan.CancelRequestedAt, &scan.ErrorCode, &scan.ErrorMessage, &summary,
		&scan.CreatedAt, &scan.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Scan{}, ErrNotFound
		}
		return Scan{}, fmt.Errorf("scan row: %w", err)
	}
	scan.ScanConfig = json.RawMessage(config)
	scan.Summary = json.RawMessage(summary)
	return scan, nil
}

func isTerminalScanStatus(status string) bool {
	switch status {
	case "COMPLETED", "PARTIALLY_COMPLETED", "FAILED", "CANCELLED":
		return true
	default:
		return false
	}
}
