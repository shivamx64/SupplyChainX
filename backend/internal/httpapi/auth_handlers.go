package httpapi

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/auth"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/database"
)

type userView struct {
	ID          uuid.UUID `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	Role        string    `json:"role"`
	CreatedAt   time.Time `json:"created_at"`
}

func toUserView(user database.User) userView {
	return userView{
		ID:          user.ID,
		Email:       user.Email,
		DisplayName: user.DisplayName,
		Role:        user.Role,
		CreatedAt:   user.CreatedAt,
	}
}

type registerRequest struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
}

func (s *server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.RegistrationOpen {
		writeError(w, r, http.StatusForbidden, "registration_closed", "self-service registration is disabled")
		return
	}
	var req registerRequest
	if err := decodeJSON(w, r, &req); err != nil {
		if !writeHTTPError(w, r, err) {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid request body")
		}
		return
	}
	user, err := s.auth.Register(r.Context(), req.Email, req.Password, req.DisplayName)
	if err != nil {
		writeDomainError(w, r, s.logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, toUserView(user))
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type loginResponse struct {
	User      userView  `json:"user"`
	CSRFToken string    `json:"csrf_token"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (s *server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeJSON(w, r, &req); err != nil {
		if !writeHTTPError(w, r, err) {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid request body")
		}
		return
	}
	result, err := s.auth.Login(r.Context(), req.Email, req.Password, r.UserAgent(), clientIP(r))
	if err != nil {
		if err == auth.ErrRateLimited {
			s.metrics.AuthFailuresTotal.WithLabelValues("rate_limited").Inc()
		}
		writeDomainError(w, r, s.logger, err)
		return
	}
	s.setSessionCookies(w, result.SessionToken, result.CSRFToken, result.ExpiresAt)
	writeJSON(w, http.StatusOK, loginResponse{
		User:      toUserView(result.User),
		CSRFToken: result.CSRFToken,
		ExpiresAt: result.ExpiresAt,
	})
}

func (s *server) handleLogout(w http.ResponseWriter, r *http.Request) {
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok || principal.SessionID == nil {
		writeError(w, r, http.StatusForbidden, "session_required", "logout requires a session credential")
		return
	}
	if err := s.auth.Logout(r.Context(), *principal.SessionID); err != nil {
		writeDomainError(w, r, s.logger, err)
		return
	}
	s.clearSessionCookies(w)
	w.WriteHeader(http.StatusNoContent)
}

type meResponse struct {
	User     userView `json:"user"`
	AuthType string   `json:"auth_type"`
	Scopes   []string `json:"scopes"`
}

func (s *server) handleMe(w http.ResponseWriter, r *http.Request) {
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "authentication_required", "authentication is required")
		return
	}
	user, err := s.store.GetUserByID(r.Context(), principal.UserID)
	if err != nil {
		writeDomainError(w, r, s.logger, err)
		return
	}
	scopes := principal.Scopes
	if principal.AuthType == auth.AuthTypeSession {
		scopes = []string{"*"}
	}
	writeJSON(w, http.StatusOK, meResponse{
		User:     toUserView(user),
		AuthType: string(principal.AuthType),
		Scopes:   scopes,
	})
}

func (s *server) setSessionCookies(w http.ResponseWriter, sessionToken, csrfToken string, expiresAt time.Time) {
	maxAge := int(time.Until(expiresAt).Seconds())
	if maxAge < 1 {
		maxAge = 1
	}
	//nolint:gosec // Secure, HttpOnly, and SameSite are set explicitly from configuration
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sessionToken,
		Path:     "/",
		Expires:  expiresAt,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	//nolint:gosec // Secure, HttpOnly, and SameSite are set explicitly from configuration
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookieName,
		Value:    csrfToken,
		Path:     "/",
		Expires:  expiresAt,
		MaxAge:   maxAge,
		HttpOnly: false,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func (s *server) clearSessionCookies(w http.ResponseWriter) {
	//nolint:gosec // Secure, HttpOnly, and SameSite are set explicitly from configuration
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	//nolint:gosec // Secure, HttpOnly, and SameSite are set explicitly from configuration
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: false,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}
