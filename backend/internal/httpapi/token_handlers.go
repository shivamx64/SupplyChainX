package httpapi

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/auth"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/database"
)

type tokenView struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	TokenPrefix string     `json:"token_prefix"`
	Scopes      []string   `json:"scopes"`
	ExpiresAt   *time.Time `json:"expires_at"`
	LastUsedAt  *time.Time `json:"last_used_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

func toTokenView(token database.APIToken) tokenView {
	return tokenView{
		ID:          token.ID,
		Name:        token.Name,
		TokenPrefix: token.TokenPrefix,
		Scopes:      token.Scopes,
		ExpiresAt:   token.ExpiresAt,
		LastUsedAt:  token.LastUsedAt,
		CreatedAt:   token.CreatedAt,
	}
}

type createTokenRequest struct {
	Name           string   `json:"name"`
	Scopes         []string `json:"scopes"`
	ExpiresInHours *int     `json:"expires_in_hours"`
}

type createTokenResponse struct {
	Token  tokenView `json:"token"`
	Secret string    `json:"secret"`
}

func (s *server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	principal, _ := auth.PrincipalFromContext(r.Context())
	if principal.AuthType != auth.AuthTypeSession {
		writeError(w, r, http.StatusForbidden, "session_required", "token creation requires a session credential")
		return
	}

	var req createTokenRequest
	if err := decodeJSON(w, r, &req); err != nil {
		if !writeHTTPError(w, r, err) {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid request body")
		}
		return
	}
	input := auth.CreateTokenInput{Name: req.Name, Scopes: req.Scopes}
	if req.ExpiresInHours != nil {
		duration := time.Duration(*req.ExpiresInHours) * time.Hour
		input.ExpiresIn = &duration
	}
	token, secret, err := s.auth.CreateAPIToken(r.Context(), principal.UserID, input)
	if err != nil {
		writeDomainError(w, r, s.logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, createTokenResponse{
		Token:  toTokenView(token),
		Secret: secret,
	})
}

func (s *server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	principal, _ := auth.PrincipalFromContext(r.Context())
	tokens, err := s.auth.ListAPITokens(r.Context(), principal.UserID)
	if err != nil {
		writeDomainError(w, r, s.logger, err)
		return
	}
	items := make([]tokenView, 0, len(tokens))
	for _, token := range tokens {
		items = append(items, toTokenView(token))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	principal, _ := auth.PrincipalFromContext(r.Context())
	if principal.AuthType != auth.AuthTypeSession {
		writeError(w, r, http.StatusForbidden, "session_required", "token revocation requires a session credential")
		return
	}
	tokenID, err := uuid.Parse(chiURLParam(r, "id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_id", "token id must be a UUID")
		return
	}
	if err := s.auth.RevokeAPIToken(r.Context(), principal.UserID, tokenID); err != nil {
		writeDomainError(w, r, s.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
