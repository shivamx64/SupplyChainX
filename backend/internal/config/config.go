package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const devSessionSecret = "dev-only-change-me-please-32bytes!" //nolint:gosec // development default; production rejects it

// Config is the complete Phase 1 runtime configuration. It is loaded from
// environment variables and validated before any dependency is opened.
type Config struct {
	Env              string
	HTTPAddr         string
	WorkerHTTPAddr   string
	DatabaseURL      string
	RedisURL         string
	SessionSecret    string
	CookieSecure     bool
	SessionTTL       time.Duration
	RegistrationOpen bool
	LogLevel         string
	ArtifactBackend  string
	ArtifactLocalDir string
	WorkspaceDir     string
	LoginRateLimit   int
	LoginRateWindow  time.Duration
	ScanRateLimit    int
	ScanRateWindow   time.Duration
	ShutdownTimeout  time.Duration

	WorkerQueueEnabled      bool
	WorkerID                string
	WorkerCapacity          int
	WorkerPollInterval      time.Duration
	WorkerHeartbeatInterval time.Duration
	WorkerLeaseTimeout      time.Duration
}

// Load reads configuration from the process environment.
func Load() (Config, error) {
	return LoadFrom(os.Getenv)
}

// LoadFrom is the testable form of Load.
func LoadFrom(getenv func(string) string) (Config, error) {
	env := strings.ToLower(strings.TrimSpace(value(getenv, "SCX_ENV", "development")))

	cfg := Config{
		Env:              env,
		HTTPAddr:         value(getenv, "SCX_HTTP_ADDR", ":8080"),
		WorkerHTTPAddr:   value(getenv, "SCX_WORKER_HTTP_ADDR", ":8081"),
		DatabaseURL:      strings.TrimSpace(getenv("SCX_DATABASE_URL")),
		RedisURL:         strings.TrimSpace(getenv("SCX_REDIS_URL")),
		SessionSecret:    value(getenv, "SCX_SESSION_SECRET", devSessionSecret),
		CookieSecure:     env == "production",
		SessionTTL:       168 * time.Hour,
		RegistrationOpen: env != "production",
		LogLevel:         strings.ToLower(value(getenv, "SCX_LOG_LEVEL", "info")),
		ArtifactBackend:  strings.ToLower(value(getenv, "SCX_ARTIFACT_BACKEND", "local")),
		ArtifactLocalDir: value(getenv, "SCX_ARTIFACT_LOCAL_DIR", "./var/artifacts"),
		WorkspaceDir:     value(getenv, "SCX_WORKSPACE_DIR", "./var/workspaces"),
		LoginRateLimit:   10,
		LoginRateWindow:  15 * time.Minute,
		ScanRateLimit:    30,
		ScanRateWindow:   time.Hour,
		ShutdownTimeout:  15 * time.Second,

		WorkerQueueEnabled:      false,
		WorkerID:                value(getenv, "SCX_WORKER_ID", ""),
		WorkerCapacity:          1,
		WorkerPollInterval:      2 * time.Second,
		WorkerHeartbeatInterval: 15 * time.Second,
		WorkerLeaseTimeout:      5 * time.Minute,
	}

	var err error
	if cfg.CookieSecure, err = boolValue(getenv, "SCX_COOKIE_SECURE", cfg.CookieSecure); err != nil {
		return Config{}, err
	}
	if cfg.RegistrationOpen, err = boolValue(getenv, "SCX_REGISTRATION_ENABLED", cfg.RegistrationOpen); err != nil {
		return Config{}, err
	}
	if cfg.SessionTTL, err = durationValue(getenv, "SCX_SESSION_TTL", cfg.SessionTTL); err != nil {
		return Config{}, err
	}
	if cfg.LoginRateLimit, err = intValue(getenv, "SCX_LOGIN_RATE_LIMIT", cfg.LoginRateLimit); err != nil {
		return Config{}, err
	}
	if cfg.LoginRateWindow, err = durationValue(getenv, "SCX_LOGIN_RATE_WINDOW", cfg.LoginRateWindow); err != nil {
		return Config{}, err
	}
	if cfg.ScanRateLimit, err = intValue(getenv, "SCX_SCAN_RATE_LIMIT", cfg.ScanRateLimit); err != nil {
		return Config{}, err
	}
	if cfg.ScanRateWindow, err = durationValue(getenv, "SCX_SCAN_RATE_WINDOW", cfg.ScanRateWindow); err != nil {
		return Config{}, err
	}
	if cfg.ShutdownTimeout, err = durationValue(getenv, "SCX_SHUTDOWN_TIMEOUT", cfg.ShutdownTimeout); err != nil {
		return Config{}, err
	}
	if cfg.WorkerQueueEnabled, err = boolValue(getenv, "SCX_WORKER_QUEUE_ENABLED", cfg.WorkerQueueEnabled); err != nil {
		return Config{}, err
	}
	if cfg.WorkerCapacity, err = intValue(getenv, "SCX_WORKER_CAPACITY", cfg.WorkerCapacity); err != nil {
		return Config{}, err
	}
	if cfg.WorkerPollInterval, err = durationValue(getenv, "SCX_WORKER_POLL_INTERVAL", cfg.WorkerPollInterval); err != nil {
		return Config{}, err
	}
	if cfg.WorkerHeartbeatInterval, err = durationValue(getenv, "SCX_WORKER_HEARTBEAT_INTERVAL", cfg.WorkerHeartbeatInterval); err != nil {
		return Config{}, err
	}
	if cfg.WorkerLeaseTimeout, err = durationValue(getenv, "SCX_WORKER_LEASE_TIMEOUT", cfg.WorkerLeaseTimeout); err != nil {
		return Config{}, err
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate rejects unsafe or incomplete configurations. Production fails
// closed; development still requires explicit database and Redis URLs.
func (c Config) Validate() error {
	switch c.Env {
	case "development", "test", "production":
	default:
		return fmt.Errorf("SCX_ENV must be development, test, or production, got %q", c.Env)
	}
	if c.HTTPAddr == "" {
		return fmt.Errorf("SCX_HTTP_ADDR must not be empty")
	}
	if c.WorkerHTTPAddr == "" {
		return fmt.Errorf("SCX_WORKER_HTTP_ADDR must not be empty")
	}
	if c.DatabaseURL == "" {
		return fmt.Errorf("SCX_DATABASE_URL is required")
	}
	if err := validateURL("SCX_DATABASE_URL", c.DatabaseURL, "postgres", "postgresql"); err != nil {
		return err
	}
	if c.RedisURL == "" {
		return fmt.Errorf("SCX_REDIS_URL is required")
	}
	if err := validateURL("SCX_REDIS_URL", c.RedisURL, "redis", "rediss"); err != nil {
		return err
	}
	if len(c.SessionSecret) < 32 {
		return fmt.Errorf("SCX_SESSION_SECRET must be at least 32 characters")
	}
	if c.Env == "production" && c.SessionSecret == devSessionSecret {
		return fmt.Errorf("SCX_SESSION_SECRET must not use the development default in production")
	}
	if c.SessionTTL <= 0 {
		return fmt.Errorf("SCX_SESSION_TTL must be positive")
	}
	if c.LogLevel != "debug" && c.LogLevel != "info" && c.LogLevel != "warn" && c.LogLevel != "error" {
		return fmt.Errorf("SCX_LOG_LEVEL must be debug, info, warn, or error")
	}
	if c.ArtifactBackend != "local" {
		return fmt.Errorf("SCX_ARTIFACT_BACKEND must be local; the S3 backend is not implemented until a later phase")
	}
	if c.ArtifactLocalDir == "" {
		return fmt.Errorf("SCX_ARTIFACT_LOCAL_DIR must not be empty")
	}
	if c.WorkspaceDir == "" {
		return fmt.Errorf("SCX_WORKSPACE_DIR must not be empty")
	}
	if c.LoginRateLimit <= 0 || c.LoginRateWindow <= 0 {
		return fmt.Errorf("login rate limit and window must be positive")
	}
	if c.ScanRateLimit <= 0 || c.ScanRateWindow <= 0 {
		return fmt.Errorf("scan rate limit and window must be positive")
	}
	if c.ShutdownTimeout <= 0 {
		return fmt.Errorf("SCX_SHUTDOWN_TIMEOUT must be positive")
	}
	if c.WorkerCapacity <= 0 {
		return fmt.Errorf("SCX_WORKER_CAPACITY must be positive")
	}
	if c.WorkerPollInterval <= 0 || c.WorkerHeartbeatInterval <= 0 || c.WorkerLeaseTimeout <= 0 {
		return fmt.Errorf("worker intervals must be positive")
	}
	if c.WorkerHeartbeatInterval >= c.WorkerLeaseTimeout {
		return fmt.Errorf("SCX_WORKER_HEARTBEAT_INTERVAL must be shorter than SCX_WORKER_LEASE_TIMEOUT")
	}
	return nil
}

func value(getenv func(string) string, key, fallback string) string {
	if v := strings.TrimSpace(getenv(key)); v != "" {
		return v
	}
	return fallback
}

func boolValue(getenv func(string) string, key string, fallback bool) (bool, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return fallback, nil
	}
	switch strings.ToLower(raw) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("%s must be a boolean, got %q", key, raw)
	}
}

func intValue(getenv func(string) string, key string, fallback int) (int, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", key, err)
	}
	return n, nil
}

func durationValue(getenv func(string) string, key string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s must be a duration such as 15m: %w", key, err)
	}
	return d, nil
}

func validateURL(key, raw string, allowedSchemes ...string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%s is not a valid URL: %w", key, err)
	}
	if u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("%s must be an absolute URL", key)
	}
	for _, scheme := range allowedSchemes {
		if strings.EqualFold(u.Scheme, scheme) {
			return nil
		}
	}
	return fmt.Errorf("%s must use one of these schemes: %s", key, strings.Join(allowedSchemes, ", "))
}
