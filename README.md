# SupplyChainX

SupplyChainX is an AI-powered software supply chain security scanner. It is being
built incrementally: first a reliable scan orchestration backend, then real
scanner adapters, policy evaluation, grounded AI explanations, and a frontend.

> **Status: Phase 1 core backend implemented, awaiting acceptance.** Scanners,
> AI, frontend, Kubernetes, and AWS are not implemented yet. The repository still
> contains the original Flask demo under `app/` as a runnable legacy artifact.

## What works today

- Go API and worker binaries with graceful shutdown and structured logs.
- PostgreSQL schema managed by embedded SQL migrations.
- Local email/password accounts with Argon2id hashing.
- Opaque sessions with CSRF protection and scoped API tokens.
- Per-user ownership of repositories and scans.
- GitHub repository URL validation and registration (no cloning yet).
- Asynchronous scan records with a fixed 10-stage pipeline, idempotent creation,
  listing, status, and cancellation.
- Durable `scan_stages` queue using `FOR UPDATE SKIP LOCKED`, retries, heartbeats,
  and lease recovery.
- Prometheus metrics, `/healthz`, `/readyz`, and request IDs.
- Docker Compose stack for PostgreSQL, Redis, migrations, API, and worker.
- OpenAPI contract and integration tests against real PostgreSQL.

Scans stay `PENDING` in Phase 1. The worker intentionally does not claim stages
until Phase 2 registers clone/scanner handlers; marking work complete without
running it would be false reporting.

## Not implemented yet

| Area | Status |
|---|---|
| Repository cloning | Phase 2 |
| Syft SBOM, Trivy, Gitleaks adapters | Phase 3 |
| OPA/Rego policies | Phase 4 |
| Rootless BuildKit image builds | Phase 5 |
| Cosign verification | Phase 6 |
| Grounded AI explanations / RAG | Phase 7 |
| Next.js frontend | Phase 8 |
| Kubernetes Jobs | Phase 9 |
| AWS deployment | Phase 10 (cost-gated) |
| GitHub App integration | Phase 11 |

## Architecture

```text
                    ┌──────────────────────────────┐
  Browser / CI ────►│  API (Go, chi)               │
                    │  auth · repos · scans · RBAC │
                    └───────┬──────────────┬───────┘
                            │              │
                  ┌─────────▼─────┐  ┌─────▼────────────┐
                  │ PostgreSQL 18 │  │ Redis 8          │
                  │ state + queue │  │ rate limits      │
                  └─────────┬─────┘  └──────────────────┘
                            │ scan_stages (SKIP LOCKED)
                    ┌───────▼──────────────────────────┐
                    │ Worker (Go)                      │
                    │ stage handlers arrive in Phase 2 │
                    └───────┬──────────────────────────┘
                            │
                    ┌───────▼──────────────┐
                    │ Local artifact store │
                    │ S3 interface later   │
                    └──────────────────────┘
```

The API and worker are separate binaries. Untrusted repository and scanner
processing belongs in the worker, never in the API process.

## Quick start

```bash
cp .env.example .env
# Set SCX_SESSION_SECRET to: openssl rand -base64 48
docker compose up --build
```

Then:

```bash
curl -s http://localhost:8080/readyz
curl -s http://localhost:8080/metrics | head
```

Register and log in:

```bash
curl -s -X POST http://localhost:8080/api/v1/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"email":"alice@example.com","password":"correct horse battery staple"}'

curl -s -c cookies.txt -X POST http://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"alice@example.com","password":"correct horse battery staple"}'
```

See [docs/API.md](docs/API.md) for the full walkthrough and
[docs/LOCAL_DEVELOPMENT.md](docs/LOCAL_DEVELOPMENT.md) for manual setup.

## Development

```bash
cd backend
go test ./...
go vet ./...
go build ./...
```

Integration tests need PostgreSQL. By default they use
`postgres://postgres:postgres@127.0.0.1:55432/supplychainx?sslmode=disable`;
override with `SCX_TEST_DATABASE_URL`. If no database is reachable, the
integration package prints a skip message and exits successfully.

Useful commands:

```bash
make test
make check
make compose-up
make openapi-lint
```

## Repository layout

```text
backend/
  cmd/api/            API entrypoint
  cmd/worker/         Worker entrypoint (health + heartbeat; queue disabled)
  cmd/migrate/        Migration runner
  internal/auth/      Argon2id, sessions, tokens, scopes, CSRF
  internal/config/    Environment validation
  internal/database/  pgx pool, migrations, SQL queries
  internal/httpapi/   Router, middleware, handlers, error contract
  internal/jobs/      Durable stage queue and lease recovery
  internal/repository URL validation and repository service
  internal/scan/      State machine and scan service
  internal/storage/   Artifact storage interface and local backend
  internal/telemetry/ Logging and Prometheus metrics
  migrations/         Embedded SQL migrations
  tests/              PostgreSQL-backed integration tests
app/                  Legacy Flask demo (untouched, not part of the new stack)
docs/                 Audit, architecture, roadmap, API, database, security
infrastructure/       Empty placeholders for later phases
```

## Security posture

- Argon2id password hashing; hashed opaque sessions and API tokens.
- Session CSRF protection; scoped bearer tokens.
- Ownership checks on every repository and scan query.
- Strict JSON parsing, body limits, URL/path validation, security headers.
- Rate-limited login and scan creation.
- No Docker socket, no shell execution, no billable AWS resources in Phase 1.
- Non-root container user; read-only configuration from the environment.

See [docs/SECURITY_BOUNDARIES.md](docs/SECURITY_BOUNDARIES.md) for the implemented
controls, known limitations, and planned boundaries.

## Documentation

- [Project audit](docs/PROJECT_AUDIT.md) — what the original repository actually contained.
- [Architecture](docs/ARCHITECTURE.md) — target design and boundaries.
- [Implementation roadmap](docs/IMPLEMENTATION_ROADMAP.md) — phases, scope, and approval gates.
- [API guide](docs/API.md) and [OpenAPI contract](docs/openapi.yaml).
- [Database](docs/DATABASE.md) — schema, state machine, queue semantics.
- [Local development](docs/LOCAL_DEVELOPMENT.md).
- [Security boundaries](docs/SECURITY_BOUNDARIES.md).

## Legacy Flask application

The original Flask CRUD demo remains under `app/` so it can be reviewed and run
during the transition. It is not the product backend. It will be retired only
after Phase 1 acceptance and a separate deletion approval.

## Roadmap

1. **Phase 1 (current):** core backend foundation.
2. Phase 2: repository cloning and workspace isolation.
3. Phase 3: Syft, Trivy, and Gitleaks adapters.
4. Phase 4: OPA/Rego policy evaluation.
5. Phase 5: rootless BuildKit image builds and image scanning.
6. Phase 6: Cosign signature verification.
7. Phase 7: grounded AI explanations with deterministic fallback.
8. Phase 8: Next.js frontend.
9. Phase 9: Kubernetes Jobs.
10. Phase 10: cost-gated AWS deployment.
11. Phase 11: GitHub App integration.

Kubernetes and AWS are deferred. No billable cloud resources are provisioned
without a documented cost estimate and explicit approval.

## License

MIT. See [LICENSE](LICENSE).
