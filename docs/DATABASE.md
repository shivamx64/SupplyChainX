# Database

Phase 1 uses PostgreSQL 18 with `pgx` and embedded `golang-migrate` migrations.
There is no ORM and no `create_all`; schema changes are explicit SQL files under
`backend/migrations/`.

## Migrations

```bash
# Apply all pending migrations
SCX_DATABASE_URL='postgres://scx:scx@127.0.0.1:5432/supplychainx?sslmode=disable' \
  go run ./backend/cmd/migrate

# Roll everything back (maintenance only; requires an explicit -down flag)
SCX_DATABASE_URL='...' go run ./backend/cmd/migrate -down
```

Migrations are embedded into the binary with `go:embed`. Compose runs the
`migrate` service before the API and worker start.

## Phase 1 tables

| Table | Purpose |
|---|---|
| `users` | Local accounts. Email uniqueness is enforced case-insensitively via `lower(email)`. Passwords are Argon2id PHC strings. |
| `sessions` | Opaque session tokens stored as SHA-256 hashes, plus a CSRF token hash and expiry. |
| `api_tokens` | Scoped API tokens. Only the SHA-256 hash and a display prefix are stored. |
| `repositories` | Registered GitHub repositories, owned by a user. Soft-deleted via `deleted_at`. |
| `scans` | Scan lifecycle state, requested commit/branch, config hash, summary, and terminal status. |
| `scan_stages` | Fixed ordered stage rows with attempt counts, heartbeat, metrics, and error fields. |
| `artifacts` | Metadata for stored artifacts. Phase 1 creates the schema; artifact writes begin with scanners. |
| `scan_events` | Append-only audit trail for scan and stage transitions. |
| `worker_heartbeats` | Last-seen data for worker processes. |

Scanner-specific tables (`sboms`, `components`, `vulnerabilities`, `findings`,
`container_images`, `image_signatures`, policy tables, AI explanations, reports)
are deliberately not created yet.

## Ownership

- `repositories.owner_id` references `users(id)`.
- `scans.requested_by` references `users(id)`.
- Every repository and scan query includes the caller's user ID. Cross-user
  access returns `404`, not `403`, to avoid confirming resource existence.
- Deleting a user cascades to sessions, tokens, and repositories. Scan deletion
  uses `ON DELETE RESTRICT` on repositories; repositories are soft-deleted
  instead, preserving scan history.

## Scan state machine

```text
PENDING -> RUNNING -> COMPLETED
PENDING -> RUNNING -> PARTIALLY_COMPLETED
PENDING -> RUNNING -> FAILED
PENDING -> CANCELLED
RUNNING -> CANCELLED
```

Terminal states never transition again. Cancellation is atomic: the scan row is
locked, then non-terminal stages are marked `CANCELLED` in the same transaction.

Stage states:

```text
PENDING -> RUNNING -> SUCCEEDED
PENDING -> SKIPPED
PENDING -> CANCELLED
RUNNING -> PENDING     (retry after a failed attempt)
RUNNING -> FAILED
RUNNING -> CANCELLED
```

Required-stage failure makes the final scan `FAILED`. Optional-stage failure
makes it `PARTIALLY_COMPLETED`. All required stages succeeding yields
`COMPLETED`.

## Durable queue

`scan_stages` is the durable queue. Workers claim work with:

```sql
SELECT ...
FROM scan_stages ss
JOIN scans s ON s.id = ss.scan_id
WHERE ss.status = 'PENDING'
  AND s.status IN ('PENDING', 'RUNNING')
  AND s.cancel_requested_at IS NULL
ORDER BY ss.position
FOR UPDATE OF ss SKIP LOCKED
LIMIT 1;
```

The same transaction marks the stage `RUNNING`, increments `attempt`, sets the
scan to `RUNNING` on first claim, and writes a `scan_events` row. Multiple
workers can therefore claim disjoint stages without a separate queue service.

- `heartbeat_at` supports lease recovery. `RequeueStale` returns expired
  `RUNNING` stages to `PENDING` until `max_attempts` is exhausted.
- `position` preserves the fixed pipeline order; timestamps are not used for
  ordering because rows created in one transaction share `now()`.
- Redis is not the source of truth for scan state. It is used for rate limiting,
  health checks, and future cancellation/progress coordination.

## Idempotency

`scans` has a partial unique index on `(requested_by, idempotency_key)`. The
service checks for an existing row before consuming rate-limit budget, and also
handles the unique-violation race by returning the existing scan.

## Tests

Integration tests create and drop `supplychainx_test` using
`SCX_TEST_DATABASE_URL` (default:
`postgres://postgres:postgres@127.0.0.1:55432/supplychainx?sslmode=disable`).
If PostgreSQL is unreachable, the integration package prints a skip message and
exits successfully. Migration up/down/up is tested against a separate temporary
database.
