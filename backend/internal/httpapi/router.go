package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/auth"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/config"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/database"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/repository"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/scan"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/storage"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/telemetry"
)

const (
	sessionCookieName = "scx_session"
	csrfCookieName    = "scx_csrf"
)

type Deps struct {
	Config       config.Config
	Version      string
	Logger       *slog.Logger
	Metrics      *telemetry.Metrics
	Store        *database.Store
	Redis        *redis.Client
	Auth         *auth.Service
	Repositories *repository.Service
	Scans        *scan.Service
	Storage      storage.Store
}

type server struct {
	cfg          config.Config
	version      string
	logger       *slog.Logger
	metrics      *telemetry.Metrics
	store        *database.Store
	redis        *redis.Client
	auth         *auth.Service
	repositories *repository.Service
	scans        *scan.Service
	storage      storage.Store
}

func NewRouter(deps Deps) http.Handler {
	s := &server{
		cfg:          deps.Config,
		version:      deps.Version,
		logger:       deps.Logger,
		metrics:      deps.Metrics,
		store:        deps.Store,
		redis:        deps.Redis,
		auth:         deps.Auth,
		repositories: deps.Repositories,
		scans:        deps.Scans,
		storage:      deps.Storage,
	}

	r := chi.NewRouter()
	r.Use(requestIDMiddleware)
	r.Use(s.recoverMiddleware)
	r.Use(s.loggingMiddleware)
	r.Use(securityHeadersMiddleware)

	r.Get("/healthz", s.handleHealth)
	r.Get("/readyz", s.handleReady)
	r.Method(http.MethodGet, "/metrics", promhttp.HandlerFor(deps.Metrics.Registry, promhttp.HandlerOpts{
		ErrorHandling: promhttp.ContinueOnError,
	}))

	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/auth/register", s.handleRegister)
		r.Post("/auth/login", s.handleLogin)

		r.Group(func(r chi.Router) {
			r.Use(s.authenticate)

			r.Get("/me", s.handleMe)
			r.With(s.requireCSRF).Post("/auth/logout", s.handleLogout)

			r.With(s.requireScope("tokens:read")).Get("/tokens", s.handleListTokens)
			r.With(s.requireCSRF).Post("/tokens", s.handleCreateToken)
			r.With(s.requireCSRF).Delete("/tokens/{id}", s.handleRevokeToken)

			r.With(s.requireScope("repos:read"), s.requireCSRF).Post("/repositories/validate", s.handleValidateRepository)
			r.With(s.requireScope("repos:read")).Get("/repositories", s.handleListRepositories)
			r.With(s.requireScope("repos:read")).Get("/repositories/{id}", s.handleGetRepository)
			r.With(s.requireScope("repos:write"), s.requireCSRF).Post("/repositories", s.handleCreateRepository)
			r.With(s.requireScope("repos:write"), s.requireCSRF).Delete("/repositories/{id}", s.handleDeleteRepository)

			r.With(s.requireScope("scans:read")).Get("/scans", s.handleListScans)
			r.With(s.requireScope("scans:read")).Get("/scans/{id}", s.handleGetScan)
			r.With(s.requireScope("scans:write"), s.requireCSRF).Post("/scans", s.handleCreateScan)
			r.With(s.requireScope("scans:write"), s.requireCSRF).Post("/scans/{id}/cancel", s.handleCancelScan)
		})
	})

	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, http.StatusNotFound, "not_found", "route not found")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	})

	return r
}
