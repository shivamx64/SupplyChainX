package database

import (
	"context"
	"time"
)

func (s *Store) UpsertWorkerHeartbeat(ctx context.Context, workerID, version string, startedAt time.Time, capacity, activeJobs int) error {
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO worker_heartbeats (worker_id, version, started_at, last_seen_at, capacity, active_jobs)
		VALUES ($1, $2, $3, now(), $4, $5)
		ON CONFLICT (worker_id) DO UPDATE
		SET version = EXCLUDED.version,
		    last_seen_at = now(),
		    capacity = EXCLUDED.capacity,
		    active_jobs = EXCLUDED.active_jobs
	`, workerID, version, startedAt, capacity, activeJobs)
	return err
}
