package httpapi

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/auth"
)

type repositoryURLRequest struct {
	URL string `json:"url"`
}

type repositoryValidationResponse struct {
	Owner        string `json:"owner"`
	Name         string `json:"name"`
	CanonicalURL string `json:"canonical_url"`
}

func (s *server) handleValidateRepository(w http.ResponseWriter, r *http.Request) {
	var req repositoryURLRequest
	if err := decodeJSON(w, r, &req); err != nil {
		if !writeHTTPError(w, r, err) {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid request body")
		}
		return
	}
	parsed, err := s.repositories.Validate(req.URL)
	if err != nil {
		writeDomainError(w, r, s.logger, err)
		return
	}
	writeJSON(w, http.StatusOK, repositoryValidationResponse{
		Owner:        parsed.Owner,
		Name:         parsed.Name,
		CanonicalURL: parsed.CanonicalURL,
	})
}

func (s *server) handleCreateRepository(w http.ResponseWriter, r *http.Request) {
	principal, _ := auth.PrincipalFromContext(r.Context())

	var req repositoryURLRequest
	if err := decodeJSON(w, r, &req); err != nil {
		if !writeHTTPError(w, r, err) {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid request body")
		}
		return
	}
	repo, err := s.repositories.Create(r.Context(), principal.UserID, req.URL)
	if err != nil {
		writeDomainError(w, r, s.logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, repo)
}

func (s *server) handleListRepositories(w http.ResponseWriter, r *http.Request) {
	principal, _ := auth.PrincipalFromContext(r.Context())
	limit, offset, err := parseLimitOffset(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	repos, err := s.repositories.List(r.Context(), principal.UserID, limit, offset)
	if err != nil {
		writeDomainError(w, r, s.logger, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":  repos,
		"limit":  limit,
		"offset": offset,
	})
}

func (s *server) handleGetRepository(w http.ResponseWriter, r *http.Request) {
	principal, _ := auth.PrincipalFromContext(r.Context())
	repoID, err := uuid.Parse(chiURLParam(r, "id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_id", "repository id must be a UUID")
		return
	}
	repo, err := s.repositories.Get(r.Context(), principal.UserID, repoID)
	if err != nil {
		writeDomainError(w, r, s.logger, err)
		return
	}
	writeJSON(w, http.StatusOK, repo)
}

func (s *server) handleDeleteRepository(w http.ResponseWriter, r *http.Request) {
	principal, _ := auth.PrincipalFromContext(r.Context())
	repoID, err := uuid.Parse(chiURLParam(r, "id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_id", "repository id must be a UUID")
		return
	}
	if err := s.repositories.Delete(r.Context(), principal.UserID, repoID); err != nil {
		writeDomainError(w, r, s.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
