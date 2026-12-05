# Security Boundaries

This document describes what Phase 1 actually enforces. It distinguishes
implemented controls from controls planned for later phases.

## Trust boundaries

```text
Browser / CLI
    │  HTTPS (terminated by a proxy in deployment)
    ▼
API process ──────────────► PostgreSQL (authoritative state)
    │        └────────────► Redis (rate limits, health, future coordination)
    │        └────────────► Artifact store (local filesystem in Phase 1)
    │
    │  durable queue rows (scan_stages)
    ▼
Worker process (untrusted scanner execution in later phases)
```

The API and worker are separate binaries. In later phases the worker is the
component that touches untrusted repositories, SBOMs, container images, and
scanner output; it must not share the API's credentials or network identity.

## Implemented controls

### Authentication

- Passwords are hashed with Argon2id (64 MiB, 3 iterations, 2 lanes, 16-byte
  salt, 32-byte key) and stored in PHC format.
- Session and API tokens are 256-bit random values. Only SHA-256 hashes are
  stored. Session cookies are `HttpOnly`, `SameSite=Lax`, and `Secure` when
  configured (default in production).
- API tokens use the `scx_pat_` prefix, explicit scopes, optional expiry, and
  revocation. Revoked and expired tokens are rejected at lookup.
- Sessions expire server-side. Disabled users are rejected during session and
  token lookup.
- Login errors do not reveal whether an email exists.

### CSRF

Cookie-authenticated state-changing requests require `X-CSRF-Token` matching the
session's stored CSRF hash in constant time. Bearer tokens bypass CSRF because
they are not automatically attached by browsers. The CSRF cookie is readable by
design; the session cookie is not.

### Authorization

- Every repository and scan query is scoped by owner ID.
- Cross-user reads, deletes, and cancellations return `404` to avoid confirming
  existence.
- API token scopes are enforced before handlers run. Sessions hold all scopes.
- Token creation and revocation require a session credential. API tokens cannot
  mint or revoke tokens, so a compromised token cannot escalate its own scopes.
- Repository deletion is rejected while `PENDING` or `RUNNING` scans exist.

### Input handling

- JSON bodies are limited to 1 MiB, require `application/json`, reject unknown
  fields, and reject trailing data.
- Repository URLs accept only `https://github.com/{owner}/{repo}` with no
  credentials, port, query, fragment, traversal, or control characters.
- Branch names reject leading `-`, `..`, `//`, and unsupported characters.
- Commit SHAs are 7–40 hexadecimal characters.
- UUID path and query parameters are parsed and rejected on failure.
- Idempotency keys are restricted to 128 safe characters.

### Rate limiting

Login attempts are limited per client IP and normalized email; scan creation is
limited per user. Both use Redis fixed windows. The client IP is taken from the
TCP peer address, not `X-Forwarded-For`; a trusted-proxy configuration is a later
deployment concern.

### Data and logs

- Structured logs contain request ID, method, route, status, duration, byte
  count, remote IP, and user ID. They do not contain bodies, cookies, bearer
  tokens, passwords, or CSRF values.
- API responses set `Cache-Control: no-store`, `X-Content-Type-Options:
  nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, and a
  restrictive CSP.
- Readiness errors are logged with detail but returned generically.
- The artifact store rejects absolute paths, `..`, backslashes, NUL bytes, and
  empty path segments. Files are written to a temporary file, synced, chmod
  `0600`, and atomically renamed under a `0700` root.

### Process boundaries

- Both containers run as a non-root user (UID 10001).
- The API does not expose a Docker socket, and Phase 1 builds no images.
- The worker queue loop is disabled until stage handlers exist, preventing a
  scan from being marked complete when nothing ran.
- Database and Redis credentials come from environment variables, never source
  code. Production rejects the development session secret.

## Planned controls (not implemented yet)

| Phase | Control |
|---|---|
| 2 | Isolated clone workspace, repository allowlist, size/time limits, no shell interpolation |
| 3 | Scanner subprocess sandboxing, output size caps, typed adapters, fixture tests |
| 4 | OPA/Rego policy evaluation and signed policy bundles |
| 5 | Rootless BuildKit image builds, no host Docker socket |
| 6 | Cosign verification and signature policy |
| 7 | Grounded AI retrieval with citation validation and deterministic fallback |
| 8 | Frontend CSP, CSRF integration, session rotation |
| 9+ | Kubernetes NetworkPolicies, service accounts, secret management, AWS IAM |

## Known Phase 1 limitations

- No email verification, password reset, MFA, OAuth, or SSO.
- No account lockout beyond fixed-window rate limiting.
- No audit log export; `scan_events` is the beginning of an audit trail.
- Local artifact storage is single-host and not encrypted at rest by the
  application.
- No TLS termination in the Go process; deploy behind a TLS proxy and set
  `SCX_COOKIE_SECURE=true`.
- No antivirus or content scanning for uploaded artifacts.
- The worker does not execute stages, so scans remain `PENDING` until Phase 2.

## Reporting

Do not open a public issue for a suspected vulnerability. Contact the repository
owner privately with reproduction steps and affected versions.
