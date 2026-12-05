# SupplyChainX — Implementation Roadmap

| Field | Value |
|---|---|
| Status | Phase 0 complete; Phase 1 implementation complete — awaiting acceptance |
| Date | 2026-12-05 |
| Companion documents | `docs/PROJECT_AUDIT.md`, `docs/ARCHITECTURE.md` |
| Working rule | One milestone at a time. No next milestone without explicit approval. |

---

## 1. How Work Proceeds

For every milestone:

1. Restate the milestone goal and scope.
2. List files to be created, modified, or removed **before** changing them.
3. Implement the smallest coherent slice.
4. Write tests alongside the code.
5. Run unit, integration, and static checks.
6. Fix regressions before moving on.
7. Update documentation truthfully.
8. Report: what was implemented, decisions, files changed, tests run/results, known limitations, and the next milestone.
9. Stop and wait for approval.

No milestone may claim a capability is complete unless it is covered by a test or a verified manual check. Planned work is labeled planned.

---

## 2. Phase Overview

| Phase | Name | Outcome | Indicative effort* |
|---|---|---|---|
| 0 | Repository audit | Truthful audit, target architecture, roadmap | Complete |
| 1 | Core backend foundation | Go API, PostgreSQL, Redis, migrations, auth, repositories, scan creation/status | 1.5–2 weeks |
| 2 | Repository acquisition | Validated URLs, secure clone, isolated workspace, metadata, ecosystem detection | 1 week |
| 3 | SBOM generation | Syft, CycloneDX/SPDX, artifact storage, SBOM explorer API | 1 week |
| 4 | Vulnerability intelligence | Trivy/Gitleaks adapters, normalized findings, filters, summaries | 1–1.5 weeks |
| 5 | Container security | Rootless image build, image scan/SBOM, Cosign signature/provenance | 2–3 weeks |
| 6 | Policy engine | OPA/Rego policies, explainable violations, policy API | 1 week |
| 7 | AI security intelligence | Retrieval, grounded explanations, deterministic fallback | 1.5–2 weeks |
| 8 | Frontend | Next.js product interface wired to real APIs | 2–3 weeks |
| 9 | Kubernetes execution | Worker image, Jobs, isolation, RBAC, NetworkPolicy | 2–3 weeks |
| 10 | AWS deployment | Cost-gated Terraform, S3/ECR, optional EKS | 1–2 weeks |
| 11 | GitHub integration | Action, PR scanning, security summary comments | 1–1.5 weeks |

\* Indicative for a solo senior engineer; includes tests and docs but not review latency. Do not treat as a commitment. Security/sandbox phases (5, 9) are the most likely to expand.

Dependency order is deliberate: local orchestration and scanner adapters must be reliable before Kubernetes; policy before AI (AI explanations should reference policy context); frontend after APIs stabilize; AWS last.

---

## 3. Phase 0 — Repository Audit (Complete)

### Delivered

- `docs/PROJECT_AUDIT.md` — as-built audit with verified defects, reuse assessment, and migration strategy.
- `docs/ARCHITECTURE.md` — proposed modular monolith, data model, state machine, scanner contracts, security boundaries, AI/RAG design, deployment and cost constraints.
- `docs/IMPLEMENTATION_ROADMAP.md` — this document.

### Key findings

- The repository is a 252-LOC Flask CRUD demo plus a CI pipeline, not the platform described in the README.
- 36 of 58 tracked files are empty placeholders.
- `/metrics` and the Redis module are broken; production runs `DevelopmentConfig`.
- No auth, scan domain, workers, SBOM persistence, policy engine, AI, frontend, or infrastructure.
- CI has real Trivy/Semgrep/Cosign/ECR steps but no verification/attestation and uses mutable action refs.

### Approval required

Approve the audit and target architecture before Phase 1. Specifically confirm:

1. Go rewrite-in-parallel, retiring Flask after Phase 1 acceptance.
2. `chi` + `pgx`/`sqlc` + `golang-migrate` + PostgreSQL queue + Redis coordination.
3. Local-first scanning; Kubernetes and AWS deferred.
4. No billable AWS resources without written approval.
5. Phase 1 scope below.

---

## 4. Phase 1 — Core Backend Foundation

### Goal

Deliver a working, tested Go API with authentication, repository management, and asynchronous scan creation/status management. No repository cloning or scanning yet; those begin in Phase 2.

### Scope

- New `backend/` Go module; do not modify `app/` Flask code.
- Configuration loading and validation from environment variables.
- PostgreSQL connection pool and SQL migrations.
- Redis connection for coordination (health check, rate limiting, cancellation channel scaffolding).
- Authentication: register, login, logout, current user, API tokens.
- Authorization: per-user ownership of repositories and scans.
- Repository registration and validation metadata (URL structure only; clone in Phase 2).
- Scan creation, listing, detail, cancellation, and explicit state machine.
- Durable `scan_stages` rows and a worker skeleton with health/readiness and a queue-claim loop that is disabled by default until Phase 2 stage handlers exist.
- Structured logging, request IDs, graceful shutdown, health/readiness endpoints.
- Local Docker Compose for API, worker, PostgreSQL, Redis, and migrations.
- OpenAPI contract and generated request/response validation where practical.

### Explicitly out of scope

- Cloning repositories.
- Running Syft/Trivy/Gitleaks/Cosign/OPA.
- AI.
- Frontend.
- Kubernetes.
- AWS.
- GitHub OAuth (local email/password and API tokens only).

### Files to create (initial estimate)

```text
backend/go.mod
backend/go.sum
backend/cmd/api/main.go
backend/cmd/worker/main.go
backend/internal/config/config.go
backend/internal/config/config_test.go
backend/internal/database/db.go
backend/internal/database/migrate.go
backend/internal/database/queries/*.sql
backend/internal/database/sqlc/*.go          generated
backend/internal/auth/password.go
backend/internal/auth/session.go
backend/internal/auth/token.go
backend/internal/auth/middleware.go
backend/internal/auth/*_test.go
backend/internal/httpapi/router.go
backend/internal/httpapi/middleware.go
backend/internal/httpapi/errors.go
backend/internal/httpapi/auth_handlers.go
backend/internal/httpapi/repository_handlers.go
backend/internal/httpapi/scan_handlers.go
backend/internal/httpapi/health_handlers.go
backend/internal/httpapi/*_test.go
backend/internal/repository/url.go
backend/internal/repository/service.go
backend/internal/repository/url_test.go
backend/internal/scan/state.go
backend/internal/scan/service.go
backend/internal/scan/state_test.go
backend/internal/jobs/queue.go
backend/internal/jobs/queue_test.go
backend/internal/storage/store.go
backend/internal/storage/local.go
backend/internal/storage/local_test.go
backend/internal/telemetry/logging.go
backend/internal/telemetry/metrics.go
backend/migrations/0001_core.up.sql
backend/migrations/0001_core.down.sql
backend/tests/api_integration_test.go
backend/tests/auth_integration_test.go
backend/tests/scan_lifecycle_test.go
backend/Dockerfile
backend/Dockerfile.worker
backend/sqlc.yaml
backend/.golangci.yml
docker-compose.yml                            new root stack
.env.example                                  real configuration
Makefile                                      developer entry points
docs/API.md
docs/DATABASE.md
docs/LOCAL_DEVELOPMENT.md
docs/SECURITY_BOUNDARIES.md
.github/workflows/backend-ci.yml
```

### Files to modify

- `README.md` — replace aspirational content with a truthful product README and links.
- `.gitignore` — add Go, frontend, Terraform, artifacts, workspaces, coverage.
- `LICENSE` — add the intended license text (confirm MIT).
- `.semgrepignore` — stop excluding `.github/`.
- `.github/workflows/ci.yml` — replace with the backend workflow or retain a clearly labeled temporary legacy workflow; do not run both product and Flask pipelines by default.

### Files to leave untouched

- `app/**` — legacy Flask app, still runnable.
- `app/docker-compose.yaml` — legacy local stack.
- Existing empty infrastructure/docs placeholders — replace in their phases; do not delete without approval.

### Database (Phase 1 tables)

Create only what Phase 1 needs:

- `users`
- `sessions`
- `api_tokens`
- `repositories`
- `scans`
- `scan_stages`
- `artifacts` (schema only; used more in Phase 3)
- `scan_events`
- `worker_heartbeats`

Scanner-specific tables (`sboms`, `components`, `vulnerabilities`, `findings`, `container_images`, `image_signatures`, `policy_*`, `ai_explanations`, `reports`) are added in their phases via new migrations. Do not create a speculative full schema.

### API (Phase 1)

| Method | Path | Notes |
|---|---|---|
| `GET` | `/healthz` | Liveness |
| `GET` | `/readyz` | PostgreSQL + Redis + storage |
| `GET` | `/metrics` | Prometheus |
| `POST` | `/api/v1/auth/register` | Configurable in production |
| `POST` | `/api/v1/auth/login` | Session cookie |
| `POST` | `/api/v1/auth/logout` | Revoke session |
| `GET` | `/api/v1/me` | Current user |
| `POST` | `/api/v1/tokens` | Create API token |
| `GET` | `/api/v1/tokens` | List token metadata |
| `DELETE` | `/api/v1/tokens/{id}` | Revoke |
| `POST` | `/api/v1/repositories/validate` | URL structure only; GitHub metadata client lands in Phase 2 |
| `POST` | `/api/v1/repositories` | Register |
| `GET` | `/api/v1/repositories` | List owned |
| `GET` | `/api/v1/repositories/{id}` | Detail |
| `DELETE` | `/api/v1/repositories/{id}` | Only if no active scans |
| `POST` | `/api/v1/scans` | Async; `Idempotency-Key` |
| `GET` | `/api/v1/scans` | List owned |
| `GET` | `/api/v1/scans/{id}` | Status + stages |
| `POST` | `/api/v1/scans/{id}/cancel` | Request cancellation |

### State machine (Phase 1)

Implement the transition table and tests even though only `PENDING` and `CANCELLED` are reachable until Phase 2:

```text
PENDING -> RUNNING -> COMPLETED
PENDING -> RUNNING -> PARTIALLY_COMPLETED
PENDING -> RUNNING -> FAILED
PENDING -> CANCELLED
RUNNING -> CANCELLED
```

Invalid transitions must return a typed domain error, not silently update. Stage rows are created in a fixed order with `required` flags.

### Tests

| Test | Type | What it proves |
|---|---|---|
| Config validation | Unit | Production rejects dev defaults/missing secrets |
| Argon2id hash/verify | Unit | Password hashing works and is salted |
| Session lifecycle | Unit + integration | Create, authenticate, expire, revoke |
| API token scopes | Unit + integration | Read/write scopes enforced |
| Repository URL validation | Unit | Rejects SSRF/path traversal/non-GitHub |
| Authorization isolation | Integration | User A cannot read/cancel User B's scan |
| Scan idempotency | Integration | Replay returns the same scan |
| State transitions | Unit | Valid/invalid transitions are explicit |
| API error contract | Integration | JSON errors, request IDs, status codes |
| Graceful shutdown | Unit/integration | In-flight requests drain; DB closes |
| Migration up/down | Integration | Schema is reproducible and reversible |

Integration tests use a real PostgreSQL instance (Docker Compose or testcontainers). Unit tests do not require Docker or AWS.

### Acceptance criteria

- `docker compose up` starts PostgreSQL, Redis, migrations, API, and worker; `/readyz` is green.
- A developer can register, log in, create a repository, create a scan, fetch its status, and cancel it.
- Idempotent scan creation returns the original scan.
- User A cannot access User B's resources.
- `go test ./...`, `go vet ./...`, and `govulncheck ./...` pass.
- OpenAPI document validates and matches implemented routes.
- Logs are structured JSON with request IDs; no secrets appear in logs.
- The Flask app is untouched and the new stack is independent.
- No AWS resources are created.

### Risks

| Risk | Mitigation |
|---|---|
| Scope creep into scanning | Enforce the out-of-scope list; Phase 2 owns cloning. |
| Auth complexity | Start with email/password + API tokens; defer OAuth/SSO. |
| Test environment lacks Docker | Unit tests run without Docker; integration tests skip with a clear message if no DB is available; CI provides services. |
| Two Compose stacks confuse developers | Document legacy vs new stack; make the root Compose the product stack. |

### Phase 1 completion report

**Implemented:** Go module under `backend/` with `api`, `worker`, and `migrate`
binaries; environment validation; PostgreSQL pool and embedded migrations;
Argon2id accounts; opaque sessions with CSRF; scoped API tokens whose creation
and revocation require a session credential (tokens cannot escalate their own
scopes); repository registration; scan creation, listing, detail, idempotency,
and cancellation; fixed ordered stage rows; PostgreSQL `FOR UPDATE SKIP LOCKED`
queue with retries, heartbeats, and lease recovery; local artifact store;
structured JSON logging; request IDs; Prometheus metrics; health/readiness;
graceful shutdown; Compose stack; OpenAPI; backend CI.

**Verified on 2026-12-05:**

- `go test ./... -count=1` passed, including PostgreSQL integration tests.
- `go test -race ./... -count=1` passed.
- `go vet ./...`, `golangci-lint run ./...`, and `govulncheck ./...` passed
  (`0 issues`, no vulnerabilities).
- OpenAPI validated with Redocly (`Your API description is valid`).
- Real API and worker binaries ran against PostgreSQL 18.3 and a Redis-compatible
  test server: `/readyz` returned 200, registration/login worked, CSRF was
  enforced, repository validation and registration worked, scan creation
  returned 10 ordered stages, idempotent replay returned the same scan with
  `Idempotent-Replayed: true`, cancellation worked, API token scopes were
  enforced, metrics were exported, and SIGTERM produced graceful shutdown logs.
- `docker compose config` validated. **Docker images and Compose were not built
  or started** because the audit environment has no Docker daemon.
- `app/` has no changes; no AWS resources were created.

**Known limitations:** the worker queue loop is disabled until Phase 2 registers
stage handlers, so scans remain `PENDING`; SQL is hand-written with `pgx` rather
than sqlc-generated; artifact storage is local-only; no email verification,
password reset, MFA, or OAuth; integration tests skip cleanly when PostgreSQL is
unavailable.

Before Phase 2, review this report and explicitly approve the next milestone.

---

## 5. Phase 2 — Repository Acquisition

### Goal

Securely clone a validated public GitHub repository into an isolated workspace, extract metadata, and detect ecosystems. The API remains uninvolved in execution.

### Scope

- Worker claims `CLONING` and `ANALYZING` stages.
- Strict GitHub URL validation and SSRF prevention.
- GitHub metadata client with rate-limit handling.
- Hardened `git clone` with no hooks, no submodules, no LFS smudge, depth 1, timeout, size/file limits.
- Workspace lifecycle: create, permissions, cleanup, orphan reaper.
- Commit SHA, branch, default branch, repository size, language/manifest detection.
- Stage events and structured logs.
- Cancellation during clone.
- Containerized worker with non-root user and no host Docker socket.

### Files (indicative)

```text
backend/internal/repository/url.go              extend
backend/internal/repository/github.go
backend/internal/repository/clone.go
backend/internal/repository/workspace.go
backend/internal/repository/analyze.go
backend/internal/repository/*_test.go
backend/internal/worker/clone_handler.go
backend/internal/worker/analyze_handler.go
backend/internal/worker/worker.go
backend/tests/clone_integration_test.go
backend/tests/workspace_test.go
```

### Security tests

- Reject `http://`, `git://`, `ssh://`, `file://`, IP literals, localhost, userinfo, ports, query strings, fragments, traversal, encoded traversal, and non-GitHub hosts.
- Reject oversized repositories and excessive file counts.
- Verify hooks never execute; submodules are not cloned; LFS smudge is disabled.
- Verify symlinks cannot escape the workspace.
- Verify timeout and cancellation kill the clone and clean up.
- Verify no GitHub token appears in logs or command lines.
- Verify workspace permissions are 0700 and cleanup runs on success/failure/cancel.

### Acceptance criteria

- A valid public repo reaches `ANALYZING` and records commit SHA, branch, size, languages, and manifests.
- A repository without a Dockerfile is handled without error.
- An invalid/private/oversized repo fails with a typed, user-safe error.
- Cancellation during clone leaves no orphan workspace.
- Worker restart/reaper cleans stale workspaces.
- Tests cover failure paths, not only the happy path.

### Out of scope

- SBOM generation (Phase 3).
- Scanning (Phase 4).
- Private repositories.

---

## 6. Phase 3 — SBOM Generation

### Goal

Generate CycloneDX and SPDX SBOMs with Syft, store them as artifacts, persist component metadata and dependency edges, and expose download endpoints.

### Scope

- Syft adapter with version detection and typed errors.
- CycloneDX/SPDX parsers.
- Component and edge persistence; direct/transitive where the graph supports it.
- Artifact storage (local first; S3 interface ready).
- `SBOM_GENERATION` stage.
- SBOM metadata/components/download APIs.
- Empty-SBOM behavior.

### Files (indicative)

```text
backend/internal/scanner/contract.go
backend/internal/scanner/exec/exec.go
backend/internal/scanner/syft/syft.go
backend/internal/scanner/syft/parse.go
backend/internal/scanner/syft/*_test.go
backend/internal/sbom/service.go
backend/internal/sbom/cyclonedx.go
backend/internal/sbom/spdx.go
backend/internal/sbom/*_test.go
backend/internal/worker/sbom_handler.go
backend/migrations/0002_sbom.up.sql
backend/migrations/0002_sbom.down.sql
backend/tests/sbom_integration_test.go
security/examples/                           intentionally vulnerable fixtures
```

### Tests

- Parser fixtures for CycloneDX and SPDX, including missing fields, malformed JSON, duplicate components, and cycles.
- Direct/transitive classification with a known graph; `NULL` when unknown.
- Artifact checksum and content-type correctness.
- Download authorization (owner only).
- Empty SBOM succeeds with zero components.
- Syft missing → typed `ErrToolUnavailable`, stage fails/skips according to policy.

### Acceptance criteria

- A scan produces both SBOM formats and persists components/edges.
- The API returns component counts, filters, and a downloadable SBOM with a checksum.
- Raw SBOMs are not stored in PostgreSQL.
- Direct/transitive is never guessed.
- Tests run without Syft installed (fixtures), plus an optional integration test when it is.

---

## 7. Phase 4 — Vulnerability Intelligence

### Goal

Integrate Trivy and Gitleaks, normalize findings, deduplicate, expose filtering and summaries, and preserve raw reports.

### Scope

- Trivy adapter for SBOM vulnerability scanning and configuration scanning.
- Gitleaks adapter for secrets, with redaction.
- Finding normalization and fingerprinting.
- Severity mapping, CVSS, fixed versions, direct/transitive join.
- `VULNERABILITY_SCANNING` stage.
- Findings list/detail APIs with filters and cursor pagination.
- Scan summary counts.
- Default report-only behavior; policy thresholds in Phase 6.

### Files (indicative)

```text
backend/internal/scanner/trivy/trivy.go
backend/internal/scanner/trivy/parse.go
backend/internal/scanner/gitleaks/gitleaks.go
backend/internal/scanner/gitleaks/parse.go
backend/internal/findings/service.go
backend/internal/findings/normalize.go
backend/internal/findings/fingerprint.go
backend/internal/findings/*_test.go
backend/internal/worker/vuln_handler.go
backend/migrations/0003_findings.up.sql
backend/migrations/0003_findings.down.sql
backend/tests/findings_integration_test.go
security/trivy/trivy.yaml
security/gitleaks/gitleaks.toml
```

### Tests

- Fixture parsing for Trivy repo/image/config JSON and Gitleaks JSON.
- Severity mapping, missing CVSS, unknown severity.
- Dedupe across duplicate package paths and repeated findings.
- Secret redaction: raw secret never appears in DB, logs, or API.
- Filters: severity, ecosystem, type, package, fix availability, direct/transitive.
- Pagination stability.
- Summary counts match persisted findings.

### Acceptance criteria

- A scan yields normalized findings with stable fingerprints and a summary.
- Raw reports are artifacts; findings are queryable.
- Secrets are redacted everywhere.
- Filters and pagination work with real data.
- Tests do not require Trivy/Gitleaks binaries.

---

## 8. Phase 5 — Container Security

### Goal

Build a container image only when safe and requested, scan it, generate an image SBOM, inspect configuration, and verify signatures/provenance where available.

### Scope

- Dockerfile detection/validation.
- Rootless BuildKit build with network disabled by default, resource limits, timeout, no host socket.
- Image archive storage and metadata extraction via `go-containerregistry`.
- Trivy image scan and Syft image SBOM.
- Cosign verification with identity/issuer policy; signature/provenance states.
- `IMAGE_BUILD`, `IMAGE_SCANNING`, `SIGNATURE_VERIFICATION` stages.
- Feature flag `SCX_ENABLE_IMAGE_BUILD` default `false`.
- Container security APIs.

### Files (indicative)

```text
backend/internal/image/dockerfile.go
backend/internal/image/buildkit.go
backend/internal/image/metadata.go
backend/internal/image/*_test.go
backend/internal/scanner/cosign/cosign.go
backend/internal/scanner/cosign/parse.go
backend/internal/scanner/cosign/*_test.go
backend/internal/worker/image_build_handler.go
backend/internal/worker/image_scan_handler.go
backend/internal/worker/signature_handler.go
backend/migrations/0004_container.up.sql
backend/migrations/0004_container.down.sql
backend/tests/image_integration_test.go
security/cosign/verify-policy.example.yaml
```

### Security requirements

- No host Docker socket.
- Rootless BuildKit only; fail closed if unavailable.
- Network disabled by default; allowlist proxy only if a Dockerfile requires downloads.
- CPU/memory/disk/process limits and stage timeout.
- Build context sanitized; no secrets in build args.
- Never execute the built image.
- Verify by digest, not mutable tag.
- Distinguish `verified`, `signed_unverified`, `unsigned`, `verification_failed`, `provenance_verified`, `provenance_unavailable`, `provenance_invalid`.
- Do not treat a signature alone as trust.

### Tests

- Dockerfile validation fixtures (valid, malformed, multi-stage, remote ADD, root user).
- Fake builder and fake Cosign outputs; integration gated by `SCX_ENABLE_IMAGE_BUILD`.
- Build timeout/cancellation cleanup.
- Unsigned vs signed-but-unverified vs verified classification.
- Image config parsing: env keys only, no values.
- Missing Dockerfile → stages `SKIPPED`, scan completes.
- Build failure → optional stage failed, scan `PARTIALLY_COMPLETED`.

### Acceptance criteria

- With builds enabled and rootless BuildKit available, a Dockerfile repo produces an image archive, image SBOM, image findings, and signature status.
- Without builds, image stages are skipped with a clear reason and repository findings remain available.
- No privileged build path exists.
- Signature/provenance states are explicit and policy-ready.

---

## 9. Phase 6 — Policy Engine

### Goal

Evaluate findings and image metadata against configurable Rego policies, produce explainable violations, and make severity thresholds policy-driven.

### Scope

- OPA Go SDK integration.
- Policy bundle loading/versioning (embedded + override directory).
- Input builder from scan data.
- Default policies: critical vulnerabilities, high vulnerabilities, non-root, no privileged, no `latest`, signature required, metadata required.
- Policy evaluation stage and persistence.
- Policy APIs.
- `opa test` in CI.
- Report integration.

### Files (indicative)

```text
backend/internal/scanner/opa/opa.go
backend/internal/scanner/opa/input.go
backend/internal/scanner/opa/parse.go
backend/internal/scanner/opa/*_test.go
backend/internal/worker/policy_handler.go
backend/migrations/0005_policy.up.sql
backend/migrations/0005_policy.down.sql
security/policies/vulnerabilities.rego
security/policies/container.rego
security/policies/signatures.rego
security/policies/metadata.rego
security/policies/*_test.rego
backend/tests/policy_integration_test.go
```

### Policy requirements

- Every violation includes policy ID, title, description, severity, resource, result, and remediation.
- Policies are data; no hardcoded thresholds in Go.
- Policy bundle version/hash is recorded on the scan.
- Policy evaluation failure does not hide findings; scan becomes `PARTIALLY_COMPLETED`.
- Policy output is deterministic and tested.

### Tests

- Rego unit tests for each policy (pass/fail/warn).
- Go tests with fixture inputs, including empty findings, no image, unsigned image, critical with/without fix.
- Policy bundle version changes are recorded.
- Invalid policy input returns a typed error, not a panic.
- `opa test security/policies` passes in CI.

### Acceptance criteria

- A scan with critical findings fails the default policy; a clean scan passes.
- Image root/latest/signature policies produce explainable violations.
- Thresholds can be changed in Rego without code changes.
- Policy results appear in the API and report.

---

## 10. Phase 7 — AI Security Intelligence

### Goal

Provide grounded, citation-backed vulnerability explanations with a deterministic fallback and no hard dependency on an LLM.

### Scope

- Retrieval clients: OSV, NVD, GitHub Advisories; package docs optional.
- Cache and rate-limit handling.
- Structured context builder.
- Configurable OpenAI-compatible LLM provider.
- Prompt with strict JSON schema and citation validation.
- Deterministic fallback template.
- `AI_ANALYSIS` stage (optional, non-blocking) and on-demand explanation API.
- Persistence of explanations, model, prompt version, sources, token usage, latency.
- Cost controls and per-user rate limits.

### Files (indicative)

```text
backend/internal/ai/retriever.go
backend/internal/ai/osv.go
backend/internal/ai/nvd.go
backend/internal/ai/ghsa.go
backend/internal/ai/context.go
backend/internal/ai/prompt.go
backend/internal/ai/provider.go
backend/internal/ai/openai_compatible.go
backend/internal/ai/validate.go
backend/internal/ai/fallback.go
backend/internal/ai/*_test.go
backend/internal/worker/ai_handler.go
backend/migrations/0006_ai.up.sql
backend/migrations/0006_ai.down.sql
backend/tests/ai_integration_test.go
```

### Grounding rules

- Facts (CVE, affected versions, fixed versions, CVSS) come from structured retrieval, not generation.
- Every explanation lists sources; output references must be a subset of retrieved references.
- Invalid citations → retry once → deterministic fallback.
- Advisory text is untrusted; prompt-injection defenses are required.
- No secrets or repository contents are sent to the LLM.
- No API key → deterministic summaries; scan still completes.
- AI failure never fails a scan.

### Tests

- Fake OSV/NVD/GHSA HTTP servers with fixtures.
- No-key fallback produces a useful, factual summary.
- Fake LLM returns valid JSON; citations validated.
- Fake LLM invents a reference → fallback.
- Prompt injection in advisory text does not alter output schema or citations.
- Cache hit avoids duplicate calls.
- Token/latency fields persisted.
- Rate limit enforced.

### Acceptance criteria

- A finding can be explained with or without an LLM key.
- Explanations distinguish retrieved facts from interpretation and list sources.
- Invalid/hallucinated citations are rejected.
- AI does not block scan completion.
- Costs are bounded by max tokens, caching, and rate limits.

---

## 11. Phase 8 — Frontend

### Goal

Deliver a developer-focused Next.js interface backed entirely by real API data.

### Scope

- Next.js App Router, TypeScript, Tailwind, shadcn/ui, TanStack Query.
- Auth (login/register/logout), session cookie handling.
- Pages: overview, new scan, scan detail, findings, SBOM explorer, container security, policies, finding/AI detail, history.
- Real metrics only; empty/loading/error/partial states.
- Responsive tables, filters, pagination, keyboard accessibility.
- OpenAPI-generated types.
- Playwright smoke tests and component tests.

### Files (indicative)

```text
frontend/package.json
frontend/next.config.ts
frontend/tsconfig.json
frontend/tailwind.config.ts
frontend/src/app/layout.tsx
frontend/src/app/page.tsx
frontend/src/app/login/page.tsx
frontend/src/app/scans/new/page.tsx
frontend/src/app/scans/[id]/page.tsx
frontend/src/app/scans/[id]/findings/page.tsx
frontend/src/app/scans/[id]/sbom/page.tsx
frontend/src/app/scans/[id]/container/page.tsx
frontend/src/app/scans/[id]/policies/page.tsx
frontend/src/app/scans/[id]/ai/page.tsx
frontend/src/app/findings/[id]/page.tsx
frontend/src/app/history/page.tsx
frontend/src/components/*
frontend/src/lib/api.ts
frontend/src/lib/queries.ts
frontend/tests/*
```

### Design requirements

- Developer-first, not generic SaaS: dense data, monospace identifiers, clear severity tokens, no decorative charts.
- Every dashboard number comes from the API; no fake statistics.
- Show "unknown" instead of guessing.
- AI content is visually distinct and always accompanied by sources.
- Responsive and accessible.

### Acceptance criteria

- A user can register/login, submit a repo, watch scan progress, inspect findings/SBOM/container/policies, read an explanation, and download a report.
- No mocked production data.
- Playwright smoke tests pass against a seeded local stack.
- API types are generated, not hand-duplicated.
- Empty and failure states are usable.

---

## 12. Phase 9 — Kubernetes Execution

### Goal

Run scans as isolated Kubernetes Jobs after the local workflow is reliable.

### Scope

- Worker container image with pinned tools.
- API creates one Job per scan via least-privilege RBAC.
- Dedicated `supplychainx-scanners` namespace.
- Restricted Pod Security Standards, non-root, read-only root FS, dropped capabilities, seccomp, resource limits, `activeDeadlineSeconds`, `backoffLimit`, `ttlSecondsAfterFinished`.
- NetworkPolicy egress allowlist.
- Service accounts with minimal permissions; no automounted token unless needed.
- Artifact upload to S3-compatible storage with scoped credentials.
- Job lifecycle: create, observe, retry, cleanup, cancel.
- Rootless BuildKit design spike; repository scans first.

### Files (indicative)

```text
infrastructure/kubernetes/base/namespace.yaml
infrastructure/kubernetes/base/api-deployment.yaml
infrastructure/kubernetes/base/api-service.yaml
infrastructure/kubernetes/base/worker-job-template.yaml
infrastructure/kubernetes/base/rbac.yaml
infrastructure/kubernetes/base/networkpolicy.yaml
infrastructure/kubernetes/base/resourcequota.yaml
infrastructure/kubernetes/base/kustomization.yaml
infrastructure/helm/supplychainx/*
backend/internal/k8s/jobs.go
backend/internal/k8s/jobs_test.go
backend/tests/kind_integration_test.go
```

### Tests

- `kubeconform`/schema validation.
- `conftest`/OPA policy tests for manifests.
- kind integration: API creates a Job; Job runs a fixture scan; artifacts appear; TTL cleanup works.
- Cancellation deletes/annotates the Job correctly.
- NetworkPolicy denies unexpected egress in a test namespace.
- No privileged/hostPath/hostNetwork in rendered manifests.
- RBAC can create/delete Jobs only in the scanner namespace.

### Acceptance criteria

- A scan runs end-to-end as a Job in kind.
- A compromised repository cannot reach the API, cloud metadata, or arbitrary internet hosts.
- Jobs are cleaned up; failed Jobs are visible and retryable.
- The API has no cluster-admin permissions.
- Local execution still works.

---

## 13. Phase 10 — AWS Deployment (Optional, Cost-Gated)

### Goal

Provide optional, cost-aware Terraform for S3/ECR first, then EKS/RDS/ElastiCache only with explicit budget approval.

### Scope

- Terraform root module with environment variables and remote state guidance.
- S3 bucket for artifacts (encryption, versioning, lifecycle, public access block).
- ECR repository (scan on push, lifecycle policy).
- IAM/IRSA roles for API/worker.
- VPC module (cost-aware; no NAT by default for demo).
- EKS, RDS, ElastiCache modules behind flags, default `false`.
- CloudWatch logging/metrics.
- Cost estimates and AWS Budgets alarms.
- `terraform plan` in CI with read-only credentials; no auto-apply.
- Teardown runbook.

### Files (indicative)

```text
infrastructure/terraform/modules/vpc/*.tf          replace empty files
infrastructure/terraform/modules/ecr/*.tf
infrastructure/terraform/modules/s3/*.tf
infrastructure/terraform/modules/eks/*.tf
infrastructure/terraform/modules/rds/*.tf
infrastructure/terraform/modules/elasticache/*.tf
infrastructure/terraform/modules/iam/*.tf
infrastructure/terraform/envs/dev/*.tf
infrastructure/terraform/envs/prod/*.tf
docs/AWS_DEPLOYMENT.md
docs/AWS_COST_AND_CLEANUP.md
scripts/aws-plan.sh
scripts/aws-destroy.sh
```

### Cost guardrails

- Do not create EKS, RDS, NAT Gateways, load balancers, or ElastiCache without written approval.
- Start with S3 + ECR only (pennies).
- Budget alarm at $20/$50/$80; hard stop guidance.
- `terraform plan` only in CI; no `apply`/`destroy` automation.
- Document approximate costs and teardown steps; verify with AWS Pricing Calculator.
- Use IRSA/OIDC; no long-lived AWS keys.

### Acceptance criteria

- `terraform validate` and `terraform plan` succeed with EKS/RDS disabled.
- S3/ECR can be created and destroyed on demand; no orphan resources.
- Cost estimate and teardown runbook are documented.
- No apply occurs without explicit approval.
- Application can use S3 via configuration without code changes.

---

## 14. Phase 11 — GitHub Integration

### Goal

Let GitHub Actions submit scans and publish security summaries, without coupling the scanner to GitHub.

### Scope

- Composite or Docker GitHub Action in `integrations/github-action/`.
- Inputs: API URL, API token, repository, commit SHA, fail-on severity, scan profile.
- Submit scan, poll status, download report/findings.
- PR comment with summary and link.
- Optional SARIF upload.
- `actionlint` and integration tests against a mock API.
- Documentation for token scopes and least privilege.

### Files (indicative)

```text
integrations/github-action/action.yml
integrations/github-action/entrypoint.sh
integrations/github-action/src/*
integrations/github-action/tests/*
integrations/github-action/README.md
.github/workflows/example-supplychainx-scan.yml
```

### Acceptance criteria

- The Action submits a scan, waits for completion, and fails the job according to policy.
- PR comments contain real counts and a link; no fabricated data.
- The Action works against the API without GitHub-specific assumptions in the scanner.
- `actionlint` passes; tests use a mock API.

---

## 15. Cross-Cutting Workstreams

### 15.1 Security

- Threat model updated each phase; review sandbox and auth changes.
- No untrusted code execution in the API.
- No shell command construction; validated args and timeouts.
- Secret redaction in logs, artifacts, and AI context.
- Dependency and action pinning; `govulncheck`; SBOM for SupplyChainX itself.
- Security review gate for Phases 2, 5, 7, and 9.

### 15.2 Testing

- Unit tests for pure logic and parsers.
- Integration tests for DB, queue, storage, and API.
- Adapter contract tests with fixtures; optional binary integration tests.
- Failure-path tests: timeout, cancellation, malformed output, missing tool, unsigned image, no LLM key.
- Frontend component and Playwright smoke tests.
- Kubernetes manifest policy tests and kind integration.
- CI runs unit tests on every PR; integration tests on PRs with service containers; scanner integration tests gated by tool availability.
- No AWS credentials required for the test suite.

### 15.3 Documentation

Maintain:

- `README.md` — product, quick start, status.
- `docs/PROJECT_AUDIT.md` — historical audit.
- `docs/ARCHITECTURE.md` — target architecture.
- `docs/IMPLEMENTATION_ROADMAP.md` — this document.
- `docs/API.md` — OpenAPI-linked endpoints.
- `docs/DATABASE.md` — schema and migrations.
- `docs/SCANNER_INTEGRATIONS.md` — adapters and versions.
- `docs/SECURITY_BOUNDARIES.md` — trust boundaries and threat model.
- `docs/LOCAL_DEVELOPMENT.md` — Compose, migrations, tests.
- `docs/DEPLOYMENT.md` — Kubernetes/AWS.
- `docs/OPERATIONS.md` — health, logs, metrics, failure recovery.
- `docs/LIMITATIONS.md` — honest limitations.

Never document a planned feature as implemented.

### 15.4 Observability

- Structured logs with request/scan/stage IDs.
- OpenTelemetry traces for HTTP, DB, stage, tool.
- Prometheus metrics for HTTP, scans, queue, workers, storage, AI, policy.
- Health/readiness endpoints.
- Alert thresholds documented.

### 15.5 Supply chain of SupplyChainX itself

- Pin GitHub Actions by SHA.
- Generate SBOMs for backend/worker/frontend images.
- Sign release images with Cosign.
- Verify signatures in release/deploy workflows.
- Run Trivy/Gitleaks/Semgrep on the repository.
- Use Dependabot/Renovate for updates.

---

## 16. Migration and Deprecation Plan

| Step | Action | Gate |
|---|---|---|
| 1 | Add `backend/` and root Compose; keep `app/` runnable. | Phase 1 start |
| 2 | Stop running Flask tests in the new product CI; keep a legacy workflow only if needed. | Phase 1 |
| 3 | After Go API acceptance, mark `app/` legacy in README/docs. | Phase 1 exit |
| 4 | With explicit approval, remove `app/`, root `requirements.txt`, and obsolete placeholders. | Separate approval |
| 5 | Replace empty Terraform/K8s/Helm placeholders in Phases 9/10; do not delete before replacement. | Phases 9/10 |
| 6 | Replace empty docs with real docs as phases land. | Continuous |
| 7 | Preserve git history; no need to keep dead code for history. | — |

**Do not delete working infrastructure.** The existing Dockerfile/Compose/CI patterns are inputs to the new system. Empty placeholders are not working infrastructure; they may be replaced when real content exists.

---

## 17. Budget Guardrails

- Development is local-first; no AWS required.
- Do not create billable AWS resources without written approval and a cost estimate.
- Never run `terraform apply` or `terraform destroy` automatically.
- Start cloud validation with S3 + ECR only.
- Full EKS/RDS/ElastiCache stack is ~$180+/month; the remaining budget is ~$99. Defer.
- Add AWS Budgets alarms and a teardown checklist before any apply.
- Document every resource's cost and cleanup command.
- Prefer `terraform plan` and LocalStack/MinIO for integration testing where practical.

---

## 18. Definition of Done

A milestone is done only when:

- The scoped functionality works end-to-end in the local stack.
- Unit tests cover happy paths and failure paths.
- Integration tests cover the database/queue/storage boundaries where applicable.
- `go test ./...`, `go vet ./...`, and `govulncheck ./...` pass (plus frontend checks when applicable).
- Migrations apply and roll back cleanly.
- API changes are reflected in OpenAPI and docs.
- Logs are structured and secrets are redacted.
- Error codes are stable and user-safe.
- Security boundaries are documented and reviewed for the phase.
- Known limitations are stated.
- The milestone report is delivered and approval is requested.

---

## 19. Risk Register

| Risk | Likelihood | Impact | Mitigation |
|---|---|---|---|
| Sandbox escape during image build | Medium | Critical | Rootless BuildKit, no host socket, network off, limits, feature flag, security review |
| Scanner tool version/output drift | High | Medium | Pin versions, fixture tests, version checks, typed parsers |
| LLM hallucination or prompt injection | Medium | High | Structured facts, citation validation, schema, fallback, untrusted-text handling |
| LLM cost/latency | Medium | Medium | Max tokens, caching, rate limits, on-demand explanations, fallback |
| AWS cost overrun | Medium | High | Defer AWS, budgets, plan-only, teardown runbook, no auto-apply |
| Scope creep | High | High | One milestone at a time; explicit out-of-scope lists; approval gates |
| Docker/rootless BuildKit unavailable locally | Medium | Medium | Feature flag; skip image stages; document; CI provides environment |
| GitHub API rate limits | Medium | Low | Optional token, cache, clear errors |
| Large/monorepo scans | Medium | Medium | Size/time limits, streaming parsers, pagination, background jobs |
| False positives erode trust | High | Medium | Show source/context, allow status/ignore, policy configurability, don't overclaim |
| Kubernetes complexity | Medium | High | Defer until local works; kind tests; restricted manifests; security review |
| Frontend scope explosion | High | Medium | API-first, fixed page list, reusable components, no fake charts |
| Two Compose stacks confuse contributors | Medium | Low | Document legacy vs product; root Compose is canonical |

---

## 20. Immediate Next Step

Phase 0 is complete. **No Phase 1 code has been written.**

To proceed, approve:

1. The audit findings and migration strategy in `docs/PROJECT_AUDIT.md`.
2. The target architecture in `docs/ARCHITECTURE.md`, especially:
   - Go modular monolith with separate API and worker.
   - `chi` + `pgx`/`sqlc` + `golang-migrate`.
   - PostgreSQL durable queue + Redis coordination.
   - OPA SDK, local-first artifact storage, rootless BuildKit.
   - AI with structured retrieval and deterministic fallback.
3. The Phase 1 scope, files, tests, and acceptance criteria above.
4. The rule that Flask is retired only after Phase 1 acceptance and a separate deletion approval.
5. The rule that AWS remains deferred and no billable resources are created without written approval.

After approval, Phase 1 will begin with a short implementation plan listing the exact files and order of work, then the foundation will be built and tested before any scanning capability is added.
