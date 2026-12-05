package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/jackc/pgx/v5"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/app"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/config"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/database"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/httpapi"
)

const testDatabaseName = "supplychainx_test"

var (
	testApp    *app.App
	testServer *httptest.Server
	testRedis  *miniredis.Miniredis
	testAdmin  *pgx.Conn
	testDSN    string
)

func TestMain(m *testing.M) {
	code, err := runTests(m)
	if err != nil {
		fmt.Fprintf(os.Stderr, "integration test setup failed: %v\n", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func runTests(m *testing.M) (int, error) {
	baseDSN := os.Getenv("SCX_TEST_DATABASE_URL")
	if baseDSN == "" {
		baseDSN = "postgres://postgres:postgres@127.0.0.1:55432/supplychainx?sslmode=disable"
	}
	adminDSN, err := withDatabase(baseDSN, "postgres")
	if err != nil {
		return 0, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "SKIP integration tests: PostgreSQL is unavailable at %s: %v\n", adminDSN, err)
		return 0, nil
	}
	testAdmin = admin

	if _, err := admin.Exec(ctx, `DROP DATABASE IF EXISTS `+testDatabaseName+` WITH (FORCE)`); err != nil {
		return 0, fmt.Errorf("drop test database: %w", err)
	}
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+testDatabaseName); err != nil {
		return 0, fmt.Errorf("create test database: %w", err)
	}
	testDSN, err = withDatabase(baseDSN, testDatabaseName)
	if err != nil {
		return 0, err
	}
	if err := database.Migrate(testDSN); err != nil {
		return 0, fmt.Errorf("migrate test database: %w", err)
	}

	testRedis, err = miniredis.Run()
	if err != nil {
		return 0, err
	}
	artifactDir, err := os.MkdirTemp("", "scx-artifacts-*")
	if err != nil {
		return 0, err
	}

	cfg := config.Config{
		Env:                     "test",
		HTTPAddr:                ":0",
		WorkerHTTPAddr:          ":0",
		DatabaseURL:             testDSN,
		RedisURL:                "redis://" + testRedis.Addr() + "/0",
		SessionSecret:           strings.Repeat("test-secret-", 4),
		CookieSecure:            false,
		SessionTTL:              time.Hour,
		RegistrationOpen:        true,
		LogLevel:                "error",
		ArtifactBackend:         "local",
		ArtifactLocalDir:        artifactDir,
		WorkspaceDir:            artifactDir,
		LoginRateLimit:          100,
		LoginRateWindow:         time.Minute,
		ScanRateLimit:           100,
		ScanRateWindow:          time.Minute,
		ShutdownTimeout:         5 * time.Second,
		WorkerCapacity:          1,
		WorkerPollInterval:      time.Second,
		WorkerHeartbeatInterval: 10 * time.Second,
		WorkerLeaseTimeout:      time.Minute,
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	application, err := app.New(context.Background(), cfg, "test", logger)
	if err != nil {
		testRedis.Close()
		_ = os.RemoveAll(artifactDir)
		return 0, err
	}
	testApp = application

	router := httpapi.NewRouter(httpapi.Deps{
		Config:       application.Config,
		Version:      application.Version,
		Logger:       application.Logger,
		Metrics:      application.Metrics,
		Store:        application.Store,
		Redis:        application.Redis,
		Auth:         application.Auth,
		Repositories: application.Repositories,
		Scans:        application.Scans,
		Storage:      application.Storage,
	})
	testServer = httptest.NewServer(router)

	code := m.Run()

	testServer.Close()
	application.Close()
	testRedis.Close()
	_ = os.RemoveAll(artifactDir)
	dropCtx, dropCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer dropCancel()
	_, _ = admin.Exec(dropCtx, `DROP DATABASE IF EXISTS `+testDatabaseName+` WITH (FORCE)`)
	_ = admin.Close(context.Background())
	return code, nil
}

func withDatabase(dsn, name string) (string, error) {
	parsed, err := url.Parse(dsn)
	if err != nil {
		return "", fmt.Errorf("parse test DSN: %w", err)
	}
	if parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("SCX_TEST_DATABASE_URL must be a URL")
	}
	parsed.Path = "/" + name
	return parsed.String(), nil
}

func truncate(t *testing.T) {
	t.Helper()
	_, err := testApp.Store.Pool.Exec(context.Background(), `
		TRUNCATE users, sessions, api_tokens, repositories, scans, scan_stages,
		         artifacts, scan_events, worker_heartbeats
		RESTART IDENTITY CASCADE
	`)
	if err != nil {
		t.Fatalf("truncate: %v", err)
	}
}

type testClient struct {
	t    *testing.T
	http *http.Client
	csrf string
}

func newClient(t *testing.T) *testClient {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &testClient{t: t, http: &http.Client{Jar: jar, Timeout: 10 * time.Second}}
}

func (c *testClient) do(method, path string, body any, headers map[string]string) (*http.Response, []byte) {
	c.t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, testServer.URL+path, reader)
	if err != nil {
		c.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	data, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		c.t.Fatal(err)
	}
	return resp, data
}

func (c *testClient) doRaw(method, path, contentType, body string, headers map[string]string) (*http.Response, []byte) {
	c.t.Helper()
	req, err := http.NewRequest(method, testServer.URL+path, strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	data, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		c.t.Fatal(err)
	}
	return resp, data
}

func (c *testClient) register(email, password string) {
	c.t.Helper()
	resp, body := c.do(http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":        email,
		"password":     password,
		"display_name": "Test User",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		c.t.Fatalf("register: status %d body %s", resp.StatusCode, body)
	}
}

func (c *testClient) login(email, password string) {
	c.t.Helper()
	resp, body := c.do(http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email":    email,
		"password": password,
	}, nil)
	if resp.StatusCode != http.StatusOK {
		c.t.Fatalf("login: status %d body %s", resp.StatusCode, body)
	}
	var payload struct {
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		c.t.Fatalf("decode login: %v", err)
	}
	if payload.CSRFToken == "" {
		c.t.Fatal("login response has no csrf_token")
	}
	c.csrf = payload.CSRFToken
}

func (c *testClient) createRepository(rawURL string) string {
	c.t.Helper()
	resp, body := c.do(http.MethodPost, "/api/v1/repositories", map[string]string{"url": rawURL}, nil)
	if resp.StatusCode != http.StatusCreated {
		c.t.Fatalf("create repository: status %d body %s", resp.StatusCode, body)
	}
	var repo struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &repo); err != nil {
		c.t.Fatal(err)
	}
	return repo.ID
}

func (c *testClient) createScan(repositoryID, key string) map[string]any {
	c.t.Helper()
	resp, body := c.do(http.MethodPost, "/api/v1/scans", map[string]string{
		"repository_id": repositoryID,
	}, map[string]string{"Idempotency-Key": key})
	if resp.StatusCode != http.StatusCreated {
		c.t.Fatalf("create scan: status %d body %s", resp.StatusCode, body)
	}
	var scan map[string]any
	if err := json.Unmarshal(body, &scan); err != nil {
		c.t.Fatal(err)
	}
	return scan
}

func decodeError(t *testing.T, body []byte) (code, requestID string) {
	t.Helper()
	var payload struct {
		Error struct {
			Code      string `json:"code"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode error body %s: %v", body, err)
	}
	return payload.Error.Code, payload.Error.RequestID
}
