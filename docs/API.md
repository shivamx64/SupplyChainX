# SupplyChainX API (Phase 1)

Base URL: `http://localhost:8080`

The machine-readable contract is [`docs/openapi.yaml`](openapi.yaml). This page
is a practical guide; the OpenAPI document is authoritative for request and
response shapes.

## Authentication

Two credential types are supported:

| Credential | Transport | CSRF |
|---|---|---|
| Session | `scx_session` HttpOnly cookie from `POST /api/v1/auth/login` | Required on state-changing requests via `X-CSRF-Token` |
| API token | `Authorization: Bearer scx_pat_...` | Not required |

Login returns the CSRF token in JSON and sets a readable `scx_csrf` cookie for a
future browser client. Send the token in the `X-CSRF-Token` header, not the
cookie value alone.

API token scopes:

- `scans:read`, `scans:write`
- `repos:read`, `repos:write`
- `tokens:read`

Sessions implicitly hold all scopes. API tokens are restricted to their
explicit scopes. Token creation and revocation require a session credential;
API tokens cannot mint or revoke tokens, which prevents scope escalation.
`tokens:write` is intentionally not a valid scope.

## Error contract

Every error is JSON:

```json
{
  "error": {
    "code": "invalid_input",
    "message": "human-readable message",
    "request_id": "4f8c2f7e-..."
  }
}
```

`X-Request-ID` is always returned. A valid client-supplied ID is preserved;
otherwise the server generates one.

| HTTP | Common codes |
|---|---|
| 400 | `invalid_json`, `empty_body`, `invalid_input`, `idempotency_key_required`, `invalid_pagination` |
| 401 | `authentication_required`, `invalid_credentials` |
| 403 | `csrf_failed`, `insufficient_scope`, `registration_closed`, `session_required` |
| 404 | `not_found` |
| 409 | `email_taken`, `repository_exists`, `active_scans`, `invalid_state` |
| 415 | `unsupported_media_type` |
| 429 | `rate_limited` |
| 500 | `internal_error` |

## Health

```bash
curl -s http://localhost:8080/healthz
curl -s http://localhost:8080/readyz
curl -s http://localhost:8080/metrics | head
```

`/readyz` checks PostgreSQL, Redis, and artifact storage. It returns `503` when
any dependency fails.

## Register and log in

```bash
curl -s -X POST http://localhost:8080/api/v1/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"email":"alice@example.com","password":"correct horse battery staple","display_name":"Alice"}'

curl -s -c cookies.txt -X POST http://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"alice@example.com","password":"correct horse battery staple"}'
```

The login response contains `csrf_token` and `expires_at`. Export it:

```bash
CSRF=$(curl -s -c cookies.txt -X POST http://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"alice@example.com","password":"correct horse battery staple"}' | jq -r .csrf_token)
```

Current principal:

```bash
curl -s -b cookies.txt http://localhost:8080/api/v1/me
```

Logout:

```bash
curl -s -b cookies.txt -X POST http://localhost:8080/api/v1/auth/logout \
  -H "X-CSRF-Token: $CSRF"
```

## API tokens

Create a read-only token:

```bash
curl -s -b cookies.txt -X POST http://localhost:8080/api/v1/tokens \
  -H 'Content-Type: application/json' \
  -H "X-CSRF-Token: $CSRF" \
  -d '{"name":"CI read-only","scopes":["scans:read","repos:read"],"expires_in_hours":720}'
```

The `secret` field is returned once. List metadata or revoke:

```bash
curl -s -b cookies.txt http://localhost:8080/api/v1/tokens
curl -s -b cookies.txt -X DELETE http://localhost:8080/api/v1/tokens/<token-id> \
  -H "X-CSRF-Token: $CSRF"
```

Use the token:

```bash
curl -s -H "Authorization: Bearer scx_pat_..." http://localhost:8080/api/v1/scans
```

## Repositories

Validate a URL without registering it:

```bash
curl -s -b cookies.txt -X POST http://localhost:8080/api/v1/repositories/validate \
  -H 'Content-Type: application/json' \
  -H "X-CSRF-Token: $CSRF" \
  -d '{"url":"https://github.com/acme/widgets"}'
```

Register, list, get, and delete:

```bash
curl -s -b cookies.txt -X POST http://localhost:8080/api/v1/repositories \
  -H 'Content-Type: application/json' \
  -H "X-CSRF-Token: $CSRF" \
  -d '{"url":"https://github.com/acme/widgets"}'

curl -s -b cookies.txt 'http://localhost:8080/api/v1/repositories?limit=50&offset=0'
curl -s -b cookies.txt http://localhost:8080/api/v1/repositories/<repo-id>
curl -s -b cookies.txt -X DELETE http://localhost:8080/api/v1/repositories/<repo-id> \
  -H "X-CSRF-Token: $CSRF"
```

Only public `https://github.com/{owner}/{repo}` URLs are accepted in Phase 1.
Deletion is a soft delete and is rejected while the repository has `PENDING` or
`RUNNING` scans.

## Scans

Create a scan. `Idempotency-Key` is required:

```bash
curl -s -b cookies.txt -X POST http://localhost:8080/api/v1/scans \
  -H 'Content-Type: application/json' \
  -H "X-CSRF-Token: $CSRF" \
  -H 'Idempotency-Key: scan-2026-12-05-001' \
  -d '{"repository_id":"<repo-id>","profile":"default"}'
```

Replaying the same key returns the original scan with HTTP `200` and
`Idempotent-Replayed: true` instead of creating a second scan.

List and inspect:

```bash
curl -s -b cookies.txt 'http://localhost:8080/api/v1/scans?status=PENDING&limit=20'
curl -s -b cookies.txt http://localhost:8080/api/v1/scans/<scan-id>
```

Cancel:

```bash
curl -s -b cookies.txt -X POST http://localhost:8080/api/v1/scans/<scan-id>/cancel \
  -H "X-CSRF-Token: $CSRF"
```

A scan created in Phase 1 stays `PENDING` until a worker executes it. The Phase 1
worker does not register stage handlers, so scans are not advanced automatically;
cancellation is fully implemented.

## Pagination

List endpoints accept `limit` (1–100, default 50) and `offset` (≥ 0, default 0).
Responses contain `items`, `limit`, and `offset`.

## Rate limits

Login is limited per client IP and email; scan creation is limited per user.
Limits are fixed windows stored in Redis and configured by
`SCX_LOGIN_RATE_LIMIT` / `SCX_LOGIN_RATE_WINDOW` and
`SCX_SCAN_RATE_LIMIT` / `SCX_SCAN_RATE_WINDOW`.
