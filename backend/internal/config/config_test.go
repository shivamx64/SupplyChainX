package config

import (
	"strings"
	"testing"
	"time"
)

func testEnv(overrides map[string]string) func(string) string {
	base := map[string]string{
		"SCX_ENV":            "test",
		"SCX_DATABASE_URL":   "postgres://user:pass@localhost:5432/scx?sslmode=disable",
		"SCX_REDIS_URL":      "redis://localhost:6379/0",
		"SCX_SESSION_SECRET": strings.Repeat("s", 40),
	}
	for key, value := range overrides {
		base[key] = value
	}
	return func(key string) string { return base[key] }
}

func TestLoadValid(t *testing.T) {
	cfg, err := LoadFrom(testEnv(nil))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if cfg.Env != "test" {
		t.Fatalf("env = %q", cfg.Env)
	}
	if cfg.HTTPAddr != ":8080" || cfg.WorkerHTTPAddr != ":8081" {
		t.Fatalf("unexpected addresses: %q %q", cfg.HTTPAddr, cfg.WorkerHTTPAddr)
	}
	if cfg.WorkerQueueEnabled {
		t.Fatal("queue loop must default to disabled")
	}
	if cfg.WorkerCapacity != 1 {
		t.Fatalf("worker capacity = %d", cfg.WorkerCapacity)
	}
	if cfg.ArtifactBackend != "local" {
		t.Fatalf("artifact backend = %q", cfg.ArtifactBackend)
	}
}

func TestLoadRequiresDatabaseAndRedis(t *testing.T) {
	for _, key := range []string{"SCX_DATABASE_URL", "SCX_REDIS_URL"} {
		t.Run(key, func(t *testing.T) {
			_, err := LoadFrom(testEnv(map[string]string{key: ""}))
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("expected %s error, got %v", key, err)
			}
		})
	}
}

func TestProductionRejectsDevelopmentSecret(t *testing.T) {
	_, err := LoadFrom(testEnv(map[string]string{
		"SCX_ENV":            "production",
		"SCX_SESSION_SECRET": "",
	}))
	if err == nil || !strings.Contains(err.Error(), "SCX_SESSION_SECRET") {
		t.Fatalf("expected production secret error, got %v", err)
	}
}

func TestProductionDefaults(t *testing.T) {
	cfg, err := LoadFrom(testEnv(map[string]string{
		"SCX_ENV":            "production",
		"SCX_SESSION_SECRET": strings.Repeat("x", 48),
	}))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if !cfg.CookieSecure {
		t.Fatal("production cookies must be secure")
	}
	if cfg.RegistrationOpen {
		t.Fatal("production registration must default closed")
	}
}

func TestRejectsUnimplementedArtifactBackend(t *testing.T) {
	_, err := LoadFrom(testEnv(map[string]string{"SCX_ARTIFACT_BACKEND": "s3"}))
	if err == nil || !strings.Contains(err.Error(), "S3 backend") {
		t.Fatalf("expected S3 not implemented error, got %v", err)
	}
}

func TestRejectsInvalidValues(t *testing.T) {
	cases := map[string]map[string]string{
		"bad env":             {"SCX_ENV": "staging"},
		"bad log level":       {"SCX_LOG_LEVEL": "verbose"},
		"bad duration":        {"SCX_SESSION_TTL": "forever"},
		"bad boolean":         {"SCX_COOKIE_SECURE": "maybe"},
		"bad worker capacity": {"SCX_WORKER_CAPACITY": "0"},
		"bad heartbeat":       {"SCX_WORKER_HEARTBEAT_INTERVAL": "10m", "SCX_WORKER_LEASE_TIMEOUT": "5m"},
		"short secret":        {"SCX_SESSION_SECRET": "short"},
		"bad database scheme": {"SCX_DATABASE_URL": "mysql://localhost/db"},
		"bad redis scheme":    {"SCX_REDIS_URL": "http://localhost:6379"},
	}
	for name, overrides := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := LoadFrom(testEnv(overrides)); err == nil {
				t.Fatal("expected configuration error")
			}
		})
	}
}

func TestDurationsAndLimits(t *testing.T) {
	cfg, err := LoadFrom(testEnv(map[string]string{
		"SCX_SESSION_TTL":          "24h",
		"SCX_LOGIN_RATE_LIMIT":     "3",
		"SCX_LOGIN_RATE_WINDOW":    "1m",
		"SCX_WORKER_QUEUE_ENABLED": "true",
		"SCX_WORKER_POLL_INTERVAL": "500ms",
	}))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if cfg.SessionTTL != 24*time.Hour || cfg.LoginRateLimit != 3 || !cfg.WorkerQueueEnabled {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}
