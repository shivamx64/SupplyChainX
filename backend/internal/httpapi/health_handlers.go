package httpapi

import (
	"context"
	"net/http"
	"time"
)

type readinessResponse struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks"`
}

func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"version": s.version,
	})
}

func (s *server) handleReady(w http.ResponseWriter, r *http.Request) {
	checks := map[string]string{
		"database": "ok",
		"redis":    "ok",
		"storage":  "ok",
	}
	ready := true

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if err := s.store.Ping(ctx); err != nil {
		ready = false
		checks["database"] = "failed"
		s.logger.WarnContext(r.Context(), "readiness database check failed", "error", err)
	}
	if err := s.redis.Ping(ctx).Err(); err != nil {
		ready = false
		checks["redis"] = "failed"
		s.logger.WarnContext(r.Context(), "readiness redis check failed", "error", err)
	}
	if err := s.storage.Health(ctx); err != nil {
		ready = false
		checks["storage"] = "failed"
		s.logger.WarnContext(r.Context(), "readiness storage check failed", "error", err)
	}

	status := http.StatusOK
	body := readinessResponse{Status: "ready", Checks: checks}
	if !ready {
		status = http.StatusServiceUnavailable
		body.Status = "unready"
	}
	writeJSON(w, status, body)
}
