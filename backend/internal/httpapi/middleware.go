package httpapi

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/auth"
)

type contextKey string

const (
	requestIDKey contextKey = "request_id"
	stateKey     contextKey = "request_state"
)

var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// requestState is shared by middleware so the outer logger can include the
// authenticated user without re-parsing the request.
type requestState struct {
	RequestID string
	UserID    string
}

func requestIDFrom(ctx context.Context) string {
	if id, ok := ctx.Value(requestIDKey).(string); ok {
		return id
	}
	return ""
}

func stateFrom(ctx context.Context) *requestState {
	if state, ok := ctx.Value(stateKey).(*requestState); ok {
		return state
	}
	return nil
}

func requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if !requestIDPattern.MatchString(id) {
			id = uuid.NewString()
		}
		state := &requestState{RequestID: id}
		ctx := context.WithValue(r.Context(), requestIDKey, id)
		ctx = context.WithValue(ctx, stateKey, state)
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (s *statusRecorder) WriteHeader(status int) {
	if s.status != 0 {
		return
	}
	s.status = status
	s.ResponseWriter.WriteHeader(status)
}

func (s *statusRecorder) Write(p []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(p)
	s.bytes += n
	return n, err
}

func (s *statusRecorder) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}

func (s *server) loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(recorder, r)

		status := recorder.status
		if status == 0 {
			status = http.StatusOK
		}
		route := chi.RouteContext(r.Context()).RoutePattern()
		if route == "" {
			route = "unmatched"
		}
		state := stateFrom(r.Context())
		requestID := requestIDFrom(r.Context())
		userID := ""
		if state != nil {
			userID = state.UserID
		}

		attrs := []any{
			"request_id", requestID,
			"method", r.Method,
			"route", route,
			"status", status,
			"bytes", recorder.bytes,
			"duration_ms", time.Since(start).Milliseconds(),
			"remote_ip", clientIP(r),
		}
		if userID != "" {
			attrs = append(attrs, "user_id", userID)
		}
		if status >= 500 {
			s.logger.Error("http request", attrs...)
		} else {
			s.logger.Info("http request", attrs...)
		}
		s.metrics.HTTPRequestsTotal.WithLabelValues(r.Method, route, strconv.Itoa(status)).Inc()
		s.metrics.HTTPRequestDuration.WithLabelValues(r.Method, route).Observe(time.Since(start).Seconds())
	})
}

func (s *server) recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				s.logger.Error("panic recovered",
					"panic", recovered,
					"request_id", requestIDFrom(r.Context()),
					"method", r.Method,
					"path", r.URL.Path,
				)
				writeError(w, r, http.StatusInternalServerError, "internal_error", "an internal error occurred")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// authenticate accepts either a session cookie or a scoped API token. There is
// no anonymous fallback: all wrapped routes require a principal.
func (s *server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, err := s.principalFor(r)
		if err != nil {
			s.metrics.AuthFailuresTotal.WithLabelValues("unauthenticated").Inc()
			writeError(w, r, http.StatusUnauthorized, "authentication_required", "authentication is required")
			return
		}
		if state := stateFrom(r.Context()); state != nil {
			state.UserID = principal.UserID.String()
		}
		next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), principal)))
	})
}

func (s *server) principalFor(r *http.Request) (auth.Principal, error) {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if header != "" {
		const prefix = "Bearer "
		if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
			return auth.Principal{}, auth.ErrInvalidCredentials
		}
		raw := strings.TrimSpace(header[len(prefix):])
		return s.auth.AuthenticateAPIToken(r.Context(), raw)
	}

	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return auth.Principal{}, auth.ErrInvalidCredentials
	}
	return s.auth.AuthenticateSession(r.Context(), cookie.Value)
}

// requireCSRF enforces the session-bound CSRF token on state-changing requests.
// API tokens are not cookie-based and therefore bypass CSRF checks.
func (s *server) requireCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := auth.PrincipalFromContext(r.Context())
		if !ok {
			writeError(w, r, http.StatusUnauthorized, "authentication_required", "authentication is required")
			return
		}
		if principal.AuthType == auth.AuthTypeSession {
			provided := r.Header.Get("X-CSRF-Token")
			if provided == "" || len(principal.CSRFTokenHash) == 0 ||
				subtle.ConstantTimeCompare(auth.HashToken(provided), principal.CSRFTokenHash) != 1 {
				s.metrics.AuthFailuresTotal.WithLabelValues("csrf").Inc()
				writeError(w, r, http.StatusForbidden, "csrf_failed", "a valid X-CSRF-Token header is required")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) requireScope(scope string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := auth.PrincipalFromContext(r.Context())
			if !ok || !principal.HasScope(scope) {
				s.metrics.AuthFailuresTotal.WithLabelValues("scope").Inc()
				writeError(w, r, http.StatusForbidden, "insufficient_scope", "the credential lacks the required scope: "+scope)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return strings.Trim(r.RemoteAddr, "[]")
}
