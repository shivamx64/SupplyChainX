package httpapi

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/auth"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/scan"
)

type createScanRequest struct {
	RepositoryID string  `json:"repository_id"`
	Branch       *string `json:"branch"`
	CommitSHA    *string `json:"commit_sha"`
	Profile      string  `json:"profile"`
}

func (s *server) handleCreateScan(w http.ResponseWriter, r *http.Request) {
	principal, _ := auth.PrincipalFromContext(r.Context())

	var req createScanRequest
	if err := decodeJSON(w, r, &req); err != nil {
		if !writeHTTPError(w, r, err) {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid request body")
		}
		return
	}
	repositoryID, err := uuid.Parse(strings.TrimSpace(req.RepositoryID))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_repository_id", "repository_id must be a UUID")
		return
	}
	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idempotencyKey == "" {
		writeError(w, r, http.StatusBadRequest, "idempotency_key_required", "the Idempotency-Key header is required")
		return
	}

	result, err := s.scans.Create(r.Context(), principal.UserID, scan.CreateInput{
		RepositoryID:   repositoryID,
		Branch:         req.Branch,
		CommitSHA:      req.CommitSHA,
		Profile:        req.Profile,
		IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		writeDomainError(w, r, s.logger, err)
		return
	}

	status := http.StatusCreated
	if result.Deduplicated {
		status = http.StatusOK
		w.Header().Set("Idempotent-Replayed", "true")
	} else {
		s.metrics.ScansCreatedTotal.Inc()
	}
	writeJSON(w, status, result.Scan)
}

func (s *server) handleListScans(w http.ResponseWriter, r *http.Request) {
	principal, _ := auth.PrincipalFromContext(r.Context())
	limit, offset, err := parseLimitOffset(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}

	input := scan.ListInput{Limit: limit, Offset: offset}
	if raw := strings.TrimSpace(r.URL.Query().Get("repository_id")); raw != "" {
		repositoryID, err := uuid.Parse(raw)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_repository_id", "repository_id must be a UUID")
			return
		}
		input.RepositoryID = &repositoryID
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("status")); raw != "" {
		input.Status = &raw
	}

	scans, err := s.scans.List(r.Context(), principal.UserID, input)
	if err != nil {
		writeDomainError(w, r, s.logger, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":  scans,
		"limit":  limit,
		"offset": offset,
	})
}

func (s *server) handleGetScan(w http.ResponseWriter, r *http.Request) {
	principal, _ := auth.PrincipalFromContext(r.Context())
	scanID, err := uuid.Parse(chiURLParam(r, "id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_id", "scan id must be a UUID")
		return
	}
	result, err := s.scans.Get(r.Context(), principal.UserID, scanID)
	if err != nil {
		writeDomainError(w, r, s.logger, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *server) handleCancelScan(w http.ResponseWriter, r *http.Request) {
	principal, _ := auth.PrincipalFromContext(r.Context())
	scanID, err := uuid.Parse(chiURLParam(r, "id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_id", "scan id must be a UUID")
		return
	}
	result, err := s.scans.Cancel(r.Context(), principal.UserID, scanID)
	if err != nil {
		writeDomainError(w, r, s.logger, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
