package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestHealthReadinessAndMetrics(t *testing.T) {
	client := newClient(t)
	resp, body := client.do(http.MethodGet, "/healthz", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz status %d body %s", resp.StatusCode, body)
	}
	resp, body = client.do(http.MethodGet, "/readyz", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("readyz status %d body %s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), `"database":"ok"`) {
		t.Fatalf("readyz body = %s", body)
	}
	resp, body = client.do(http.MethodGet, "/metrics", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("metrics status %d", resp.StatusCode)
	}
	if !strings.Contains(string(body), "scx_http_requests_total") {
		t.Fatalf("metrics missing request counter: %s", body)
	}
}

func TestRegisterLoginLogoutLifecycle(t *testing.T) {
	truncate(t)
	client := newClient(t)
	client.register("alice@example.com", "correct horse battery staple")

	resp, body := client.do(http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":    "ALICE@example.com",
		"password": "correct horse battery staple",
	}, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate register status %d body %s", resp.StatusCode, body)
	}
	if code, _ := decodeError(t, body); code != "email_taken" {
		t.Fatalf("duplicate register code = %q", code)
	}

	resp, body = client.do(http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email":    "alice@example.com",
		"password": "wrong password",
	}, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong password status %d body %s", resp.StatusCode, body)
	}

	resp, body = client.do(http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email":    "not-an-email",
		"password": "correct horse battery staple",
	}, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid email status %d body %s", resp.StatusCode, body)
	}

	client.login("alice@example.com", "correct horse battery staple")
	resp, body = client.do(http.MethodGet, "/api/v1/me", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("me status %d body %s", resp.StatusCode, body)
	}
	var me struct {
		User struct {
			Email string `json:"email"`
		} `json:"user"`
		AuthType string `json:"auth_type"`
	}
	if err := json.Unmarshal(body, &me); err != nil {
		t.Fatal(err)
	}
	if me.User.Email != "alice@example.com" || me.AuthType != "session" {
		t.Fatalf("unexpected me response: %s", body)
	}

	resp, body = client.do(http.MethodPost, "/api/v1/auth/logout", nil, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout status %d body %s", resp.StatusCode, body)
	}
	resp, _ = client.do(http.MethodGet, "/api/v1/me", nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("me after logout status %d", resp.StatusCode)
	}
}

func TestSessionCSRFEnforcement(t *testing.T) {
	truncate(t)
	client := newClient(t)
	client.register("csrf@example.com", "correct horse battery staple")
	client.login("csrf@example.com", "correct horse battery staple")
	token := client.csrf

	client.csrf = ""
	resp, body := client.do(http.MethodPost, "/api/v1/repositories", map[string]string{"url": "https://github.com/acme/app"}, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing csrf status %d body %s", resp.StatusCode, body)
	}
	if code, _ := decodeError(t, body); code != "csrf_failed" {
		t.Fatalf("missing csrf code = %q", code)
	}

	client.csrf = "wrong"
	resp, _ = client.do(http.MethodPost, "/api/v1/repositories", map[string]string{"url": "https://github.com/acme/app"}, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong csrf status %d", resp.StatusCode)
	}

	client.csrf = token
	resp, body = client.do(http.MethodPost, "/api/v1/repositories", map[string]string{"url": "https://github.com/acme/app"}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("valid csrf status %d body %s", resp.StatusCode, body)
	}

	resp, _ = client.do(http.MethodPost, "/api/v1/auth/logout", nil, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout with csrf status %d", resp.StatusCode)
	}
}

func TestAPITokenScopesAndRevocation(t *testing.T) {
	truncate(t)
	client := newClient(t)
	client.register("token@example.com", "correct horse battery staple")
	client.login("token@example.com", "correct horse battery staple")
	repoID := client.createRepository("https://github.com/acme/token-app")
	client.createScan(repoID, "token-scan-1")

	resp, body := client.do(http.MethodPost, "/api/v1/tokens", map[string]any{
		"name":   "read only",
		"scopes": []string{"scans:read"},
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create token status %d body %s", resp.StatusCode, body)
	}
	var created struct {
		Token struct {
			ID string `json:"id"`
		} `json:"token"`
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(created.Secret, "scx_pat_") {
		t.Fatalf("secret = %q", created.Secret)
	}

	bearer := newClient(t)
	authHeaders := map[string]string{"Authorization": "Bearer " + created.Secret}
	resp, body = bearer.do(http.MethodGet, "/api/v1/scans", nil, authHeaders)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("token list scans status %d body %s", resp.StatusCode, body)
	}
	resp, body = bearer.do(http.MethodPost, "/api/v1/scans", map[string]string{"repository_id": repoID}, map[string]string{
		"Authorization":   "Bearer " + created.Secret,
		"Idempotency-Key": "token-scan-2",
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("read-only token create scan status %d body %s", resp.StatusCode, body)
	}
	if code, _ := decodeError(t, body); code != "insufficient_scope" {
		t.Fatalf("scope error code = %q", code)
	}

	resp, body = bearer.do(http.MethodGet, "/api/v1/me", nil, authHeaders)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("token me status %d body %s", resp.StatusCode, body)
	}
	var me struct {
		AuthType string `json:"auth_type"`
	}
	if err := json.Unmarshal(body, &me); err != nil {
		t.Fatal(err)
	}
	if me.AuthType != "api_token" {
		t.Fatalf("auth type = %q", me.AuthType)
	}

	resp, body = client.do(http.MethodGet, "/api/v1/tokens", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"token_prefix"`) {
		t.Fatalf("list tokens status %d body %s", resp.StatusCode, body)
	}

	resp, body = client.do(http.MethodDelete, "/api/v1/tokens/"+created.Token.ID, nil, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke token status %d body %s", resp.StatusCode, body)
	}
	resp, _ = bearer.do(http.MethodGet, "/api/v1/scans", nil, authHeaders)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked token status %d", resp.StatusCode)
	}
}

func TestAPIErrorContract(t *testing.T) {
	truncate(t)
	client := newClient(t)

	resp, body := client.doRaw(http.MethodPost, "/api/v1/auth/register", "text/plain", "hello", nil)
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain status %d body %s", resp.StatusCode, body)
	}
	if code, requestID := decodeError(t, body); code != "unsupported_media_type" || requestID == "" {
		t.Fatalf("unexpected error body: %s", body)
	}

	resp, body = client.doRaw(http.MethodPost, "/api/v1/auth/register", "application/json", "{", nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed json status %d body %s", resp.StatusCode, body)
	}
	if code, _ := decodeError(t, body); code != "invalid_json" {
		t.Fatalf("malformed json code = %q", code)
	}

	resp, body = client.doRaw(http.MethodPost, "/api/v1/auth/register", "application/json", `{"email":"a@b.com","password":"long enough password","unexpected":true}`, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown field status %d body %s", resp.StatusCode, body)
	}

	resp, body = client.doRaw(http.MethodPost, "/api/v1/auth/register", "application/json", "", nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty body status %d body %s", resp.StatusCode, body)
	}
	if code, _ := decodeError(t, body); code != "empty_body" {
		t.Fatalf("empty body code = %q", code)
	}

	resp, body = client.do(http.MethodGet, "/api/v1/does-not-exist", nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("not found status %d body %s", resp.StatusCode, body)
	}

	resp, _ = client.do(http.MethodGet, "/healthz", nil, map[string]string{"X-Request-ID": "client-request-123"})
	if got := resp.Header.Get("X-Request-ID"); got != "client-request-123" {
		t.Fatalf("request id = %q", got)
	}
	resp, _ = client.do(http.MethodGet, "/healthz", nil, map[string]string{"X-Request-ID": "bad id with spaces"})
	if got := resp.Header.Get("X-Request-ID"); got == "" || strings.Contains(got, " ") {
		t.Fatalf("invalid request id was not replaced: %q", got)
	}
}

func TestLoginRateLimit(t *testing.T) {
	truncate(t)
	client := newClient(t)
	email := "ratelimit@example.com"
	for i := 0; i < 100; i++ {
		resp, body := client.do(http.MethodPost, "/api/v1/auth/login", map[string]string{
			"email":    email,
			"password": "wrong password value",
		}, nil)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d status %d body %s", i+1, resp.StatusCode, body)
		}
	}
	resp, body := client.do(http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email":    email,
		"password": "wrong password value",
	}, nil)
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("rate limit status %d body %s", resp.StatusCode, body)
	}
	if code, _ := decodeError(t, body); code != "rate_limited" {
		t.Fatalf("rate limit code = %q", code)
	}
}

func TestExpiredSessionAndTokenRejected(t *testing.T) {
	truncate(t)
	client := newClient(t)
	client.register("expiry@example.com", "correct horse battery staple")
	client.login("expiry@example.com", "correct horse battery staple")

	resp, body := client.do(http.MethodPost, "/api/v1/tokens", map[string]any{
		"name":   "expiry test",
		"scopes": []string{"scans:read"},
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create token status %d body %s", resp.StatusCode, body)
	}
	var created struct {
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}

	if _, err := testApp.Store.Pool.Exec(context.Background(), `
		UPDATE sessions SET expires_at = now() - interval '1 minute'
	`); err != nil {
		t.Fatal(err)
	}
	resp, _ = client.do(http.MethodGet, "/api/v1/me", nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired session status %d", resp.StatusCode)
	}

	bearer := newClient(t)
	authHeaders := map[string]string{"Authorization": "Bearer " + created.Secret}
	resp, _ = bearer.do(http.MethodGet, "/api/v1/scans", nil, authHeaders)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid token status %d", resp.StatusCode)
	}
	if _, err := testApp.Store.Pool.Exec(context.Background(), `
		UPDATE api_tokens SET expires_at = now() - interval '1 minute'
	`); err != nil {
		t.Fatal(err)
	}
	resp, _ = bearer.do(http.MethodGet, "/api/v1/scans", nil, authHeaders)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired token status %d", resp.StatusCode)
	}
}

func TestAPITokensCannotManageTokens(t *testing.T) {
	truncate(t)
	client := newClient(t)
	client.register("tokens-admin@example.com", "correct horse battery staple")
	client.login("tokens-admin@example.com", "correct horse battery staple")

	resp, body := client.do(http.MethodPost, "/api/v1/tokens", map[string]any{
		"name":   "token manager",
		"scopes": []string{"tokens:read"},
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create token status %d body %s", resp.StatusCode, body)
	}
	var created struct {
		Token struct {
			ID string `json:"id"`
		} `json:"token"`
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}

	bearer := newClient(t)
	authHeaders := map[string]string{"Authorization": "Bearer " + created.Secret}
	resp, body = bearer.do(http.MethodPost, "/api/v1/tokens", map[string]any{
		"name":   "escalated",
		"scopes": []string{"scans:write"},
	}, authHeaders)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("bearer create token status %d body %s", resp.StatusCode, body)
	}
	if code, _ := decodeError(t, body); code != "session_required" {
		t.Fatalf("bearer create token code = %q", code)
	}

	resp, body = bearer.do(http.MethodDelete, "/api/v1/tokens/"+created.Token.ID, nil, authHeaders)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("bearer revoke token status %d body %s", resp.StatusCode, body)
	}
	if code, _ := decodeError(t, body); code != "session_required" {
		t.Fatalf("bearer revoke token code = %q", code)
	}

	resp, body = client.do(http.MethodPost, "/api/v1/tokens", map[string]any{
		"name":   "unusable scope",
		"scopes": []string{"tokens:write"},
	}, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("tokens:write scope status %d body %s", resp.StatusCode, body)
	}
	if code, _ := decodeError(t, body); code != "invalid_input" {
		t.Fatalf("tokens:write scope code = %q", code)
	}
}
