# Local Development

## Prerequisites

| Tool | Version used |
|---|---|
| Go | 1.26+ (the module declares `go 1.26.0`) |
| PostgreSQL | 16+ (18 tested) |
| Redis | 7+ (8 tested) |
| Docker + Compose | Optional, for the full stack |
| Node.js | Only for OpenAPI linting; no frontend exists yet |

The Flask app under `app/` is legacy. It is not part of the SupplyChainX stack
and is intentionally left runnable during Phase 1.

## Quick start with Compose

```bash
cp .env.example .env
# Replace SCX_SESSION_SECRET with: openssl rand -base64 48
docker compose up --build
```

Services:

| Service | Address |
|---|---|
| API | http://localhost:8080 |
| Worker health | http://localhost:8081 |
| PostgreSQL | localhost:5432 (`scx` / `scx`) |
| Redis | localhost:6379 |

The `migrate` service applies migrations before the API and worker start. Check:

```bash
curl -s http://localhost:8080/readyz
curl -s http://localhost:8080/metrics | head
docker compose logs -f api worker
```

Stop and keep data:

```bash
docker compose down
```

Reset everything, including PostgreSQL and Redis data:

```bash
docker compose down -v
```

## Manual local run

Start PostgreSQL and Redis yourself, create a database, then:

```bash
cp .env.example .env
# Edit SCX_DATABASE_URL and SCX_REDIS_URL for your services.
set -a && source .env && set +a

cd backend
go run ./cmd/migrate
go run ./cmd/api        # terminal 1
go run ./cmd/worker     # terminal 2
```

The worker serves `/healthz` and `/readyz` on `:8081`. Its queue loop is disabled
in Phase 1 because no stage handlers exist yet.

## Environment variables

| Variable | Default | Notes |
|---|---|---|
| `SCX_ENV` | `development` | `development`, `test`, or `production` |
| `SCX_HTTP_ADDR` | `:8080` | API listen address |
| `SCX_WORKER_HTTP_ADDR` | `:8081` | Worker health address |
| `SCX_DATABASE_URL` | required | `postgres://` or `postgresql://` |
| `SCX_REDIS_URL` | required | `redis://` or `rediss://` |
| `SCX_SESSION_SECRET` | dev default | ≥ 32 chars; production rejects the dev default |
| `SCX_COOKIE_SECURE` | true in production | Set true behind HTTPS |
| `SCX_REGISTRATION_ENABLED` | true outside production | Production defaults closed |
| `SCX_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `SCX_SESSION_TTL` | `168h` | Session lifetime |
| `SCX_ARTIFACT_BACKEND` | `local` | Only `local` is implemented |
| `SCX_ARTIFACT_LOCAL_DIR` | `./var/artifacts` | Created with `0700` |
| `SCX_WORKSPACE_DIR` | `./var/workspaces` | Reserved for Phase 2 cloning |
| `SCX_LOGIN_RATE_LIMIT` | `10` | Per IP + email |
| `SCX_LOGIN_RATE_WINDOW` | `15m` | Fixed window |
| `SCX_SCAN_RATE_LIMIT` | `30` | Per user |
| `SCX_SCAN_RATE_WINDOW` | `1h` | Fixed window |
| `SCX_SHUTDOWN_TIMEOUT` | `15s` | Graceful drain |
| `SCX_WORKER_QUEUE_ENABLED` | `false` | Phase 1 keeps this disabled |
| `SCX_WORKER_CAPACITY` | `1` | Advertised capacity |
| `SCX_WORKER_POLL_INTERVAL` | `2s` | Reserved for Phase 2 loop |
| `SCX_WORKER_HEARTBEAT_INTERVAL` | `15s` | Must be shorter than the lease |
| `SCX_WORKER_LEASE_TIMEOUT` | `5m` | Stale-stage recovery |

Production fails closed: it rejects the development session secret, defaults
registration to closed, and sets secure cookies.

## Tests

```bash
cd backend
go test ./...                 # unit + integration
go vet ./...
```

Integration tests use a real PostgreSQL database. The default test DSN is:

```text
postgres://postgres:postgres@127.0.0.1:55432/supplychainx?sslmode=disable
```

Override it with `SCX_TEST_DATABASE_URL`. The test harness creates and drops
`supplychainx_test` and `supplychainx_test_migrations`. If PostgreSQL is not
reachable, it prints a skip message and exits successfully; CI provides the
service.

Useful targets:

```bash
make test
make check
make openapi-lint
```

## Troubleshooting

**`/readyz` returns 503.** Check `docker compose ps`; the API needs PostgreSQL,
Redis, and a writable artifact directory.

**`SCX_SESSION_SECRET must be at least 32 characters`.** Generate one with
`openssl rand -base64 48`.

**Port 5432 or 6379 already in use.** Stop the conflicting service or change the
Compose port mapping.

**Integration tests report a skip.** Start PostgreSQL on `127.0.0.1:55432` or set
`SCX_TEST_DATABASE_URL`.

**Scans stay `PENDING`.** Expected in Phase 1: the worker has no stage handlers,
so it does not claim work. Phase 2 adds cloning and scanner handlers.

## Legacy Flask app

The old stack still runs independently:

```bash
cd app
python -m venv .venv
source .venv/bin/activate
pip install -r requirements.txt
pytest
```

It is documented here only so the two stacks are not confused. New work belongs
in `backend/`.
