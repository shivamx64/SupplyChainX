# SupplyChainX — Target Architecture

| Field | Value |
|---|---|
| Status | Phase 1 core backend implemented; target architecture remains proposed |
| Date | 2026-12-05 |
| Depends on | `docs/PROJECT_AUDIT.md` |
| Scope | Architecture, domain model, security boundaries, contracts, and deployment topology for SupplyChainX |
| Implementation status | Phase 1 (API, worker skeleton, PostgreSQL state/queue, auth, repositories, scans) is implemented under `backend/`. Scanner, policy, AI, frontend, Kubernetes, and AWS sections remain design-only. See `docs/IMPLEMENTATION_ROADMAP.md` for verified status. |

---

## 1. Purpose and Scope

SupplyChainX is an AI-assisted software supply chain security scanner. A developer submits a public GitHub repository; SupplyChainX clones it in isolation, discovers dependencies, generates SBOMs, scans for vulnerabilities and misconfigurations, optionally builds and scans a container image, verifies signatures and provenance, evaluates policy, and produces a report with grounded explanations.

This document defines the target architecture. It intentionally favors a **modular monolith** over microservices. The product is early; the dominant risks are correctness, isolation, and clarity, not horizontal scale.

### 1.1 Goals

- A trustworthy scan lifecycle with explicit, testable state transitions.
- Strong isolation between the API control plane and untrusted repository execution.
- Interchangeable scanner adapters with typed contracts and raw artifact preservation.
- SBOMs and reports stored as artifacts, with metadata in PostgreSQL.
- Policy as code, not hardcoded thresholds.
- AI explanations grounded in retrieved facts, with a deterministic fallback.
- Local-first development; AWS deployment optional and cost-gated.
- Truthful documentation and tests for every implemented capability.

### 1.2 Non-goals (initially)

- Private repository scanning and GitHub App installation.
- Organization/team RBAC, SSO, and billing.
- Multi-region or multi-cluster deployment.
- Real-time streaming of scanner output.
- Malware detonation or dynamic application testing.
- Runtime workload protection (Falco) inside the product scanner.
- License compliance and legal review workflows.
- Full SLSA provenance generation for arbitrary repositories.
- A vector database or embedding pipeline before structured retrieval proves insufficient.

---

## 2. Architectural Principles

1. **Control plane / execution plane separation.** The API never clones a repository, runs a scanner, or builds an image. A worker does.
2. **PostgreSQL is the source of truth.** Scan state, stage state, findings, and metadata live in PostgreSQL. Redis is coordination, not durable truth.
3. **Artifacts by reference.** Raw SBOMs, tool JSON, logs, and reports live in object storage; PostgreSQL stores metadata, checksums, and storage keys.
4. **Explicit state machines.** Every scan and stage transition is validated in one place and covered by tests.
5. **Untrusted by default.** Repository content, Dockerfiles, package manifests, advisory text, and LLM output are untrusted inputs.
6. **No shell construction.** External tools are invoked with argument arrays and context timeouts.
7. **Policy is data.** Severity thresholds, image rules, and signature requirements are Rego policies, not Go conditionals.
8. **AI is optional.** Scanning works fully without an LLM key. Deterministic summaries are the baseline.
9. **Local-first.** The default developer experience is Docker Compose with local PostgreSQL, Redis, and filesystem artifacts. AWS is an optional deployment.
10. **No speculative abstraction.** Interfaces exist where there are at least two real implementations or a test fake is needed.

---

## 3. System Context

```mermaid
flowchart LR
    Dev[Developer] -->|HTTPS| UI[Next.js frontend]
    UI -->|/api/v1| API[Go API]
    CI[GitHub Action] -->|/api/v1 + API token| API

    API --> PG[(PostgreSQL)]
    API --> Redis[(Redis)]
    API --> Store[(Artifact store\nlocal FS or S3)]
    API -->|enqueue / observe| PG

    Worker[Scan worker] -->|claim stages| PG
    Worker -->|progress, cancel| Redis
    Worker --> Store
    Worker -->|clone| GitHub[GitHub]
    Worker -->|SBOM| Syft[Syft]
    Worker -->|vulns/misconfig| Trivy[Trivy]
    Worker -->|secrets| Gitleaks[Gitleaks]
    Worker -->|build| BuildKit[Rootless BuildKit]
    Worker -->|verify| Cosign[Cosign]
    Worker -->|policy| OPA[OPA SDK]
    Worker -->|advisories| Intel[OSV / NVD / GHSA]
    Worker -->|grounded explanation| LLM[Configurable LLM]
    API -->|explanation request| Worker
```

Trust boundaries:

- The browser and GitHub Action are untrusted clients.
- Repository content is untrusted input to the worker.
- Scanner binaries are trusted but version-pinned.
- External advisory APIs are untrusted text sources.
- The LLM is an untrusted generator whose output is validated and cited.

---

## 4. Runtime Topology

### 4.1 Local development (default)

```mermaid
flowchart TB
    subgraph Host
      UI[frontend :3000]
      API[api :8080]
      W[worker\nno public port]
      M[migrate\none-shot]
      PG[(postgres :5432)]
      R[(redis :6379)]
      FS[(./var/artifacts)]
      WS[(./var/workspaces)]
      BK[rootless buildkitd\noptional]
    end
    UI --> API
    API --> PG
    API --> R
    API --> FS
    M --> PG
    W --> PG
    W --> R
    W --> FS
    W --> WS
    W -. optional .-> BK
    W -->|egress allowlist| Internet[GitHub / OSV / NVD / GHSA]
```

- `api` and `worker` are separate containers built from the same Go module, with different entrypoints.
- The worker has no inbound public port; it exposes a health endpoint on a private port for container health checks.
- PostgreSQL and Redis use named volumes.
- Artifacts and workspaces use named volumes or bind mounts under `var/`.
- The worker does **not** mount the host Docker socket.
- Image builds are disabled by default until rootless BuildKit is verified.

### 4.2 Kubernetes (Phase 9)

- API Deployment in a `supplychainx-system` namespace.
- One Kubernetes Job per scan in a `supplychainx-scanners` namespace.
- The API creates Jobs through a least-privilege service account; it does not need cluster-admin.
- Jobs use `restricted` Pod Security Standards, non-root users, read-only root filesystems, dropped capabilities, `seccompProfile: RuntimeDefault`, resource requests/limits, `activeDeadlineSeconds`, `backoffLimit`, and `ttlSecondsAfterFinished`.
- NetworkPolicy allows egress only to GitHub, registries, advisory APIs, PostgreSQL, Redis, and the artifact store.
- Artifacts are uploaded to S3 (or an S3-compatible store) using short-lived, scoped credentials; they are not written to a shared host path.
- No `hostPath`, no privileged containers, no Docker socket.
- Image builds in Kubernetes are a design spike; repository/SBOM/vulnerability/policy scans land first.

### 4.3 AWS (Phase 10, optional)

Target: EKS for API and workers, ECR for images, S3 for artifacts, RDS PostgreSQL, ElastiCache Redis, IAM/IRSA, VPC, CloudWatch. This is **not** provisioned by default. See §22 for cost constraints.

---

## 5. Backend: Modular Monolith

### 5.1 Module layout

```text
backend/
├── cmd/
│   ├── api/main.go              HTTP API entrypoint
│   └── worker/main.go           scan worker entrypoint
├── internal/
│   ├── config/                  env loading + validation
│   ├── database/                pgx pool, transactions, migrations
│   ├── auth/                    passwords, sessions, API tokens, middleware
│   ├── repository/              GitHub URL validation, repo metadata, clone
│   ├── scan/                    scan domain, state machine, service
│   ├── jobs/                    durable stage queue, leases, retries
│   ├── worker/                  stage handlers and worker lifecycle
│   ├── scanner/
│   │   ├── contract.go          typed adapter interfaces
│   │   ├── exec/                safe subprocess execution
│   │   ├── syft/                SBOM generation
│   │   ├── trivy/               vulnerability/misconfiguration scanning
│   │   ├── gitleaks/            secret scanning
│   │   ├── cosign/              signature/provenance verification
│   │   └── opa/                 policy evaluation
│   ├── sbom/                    CycloneDX/SPDX parsing and persistence
│   ├── findings/                normalization, dedupe, filtering, summaries
│   ├── image/                   Dockerfile validation, BuildKit, OCI metadata
│   ├── storage/                 ArtifactStore interface: local, S3
│   ├── ai/                      retrieval, prompt construction, providers, fallback
│   ├── report/                  report assembly and rendering
│   ├── httpapi/                 handlers, middleware, request/response types
│   └── telemetry/               slog, OpenTelemetry, Prometheus
├── migrations/                  SQL migrations
├── tests/                       cross-package integration tests
└── go.mod
```

### 5.2 Dependency rules

- `httpapi` depends on domain services; it does not contain SQL.
- Domain services depend on repository/persistence interfaces, not HTTP types.
- `scanner/*` adapters depend on `scanner/contract.go` and `storage`, not on `httpapi`.
- `worker` depends on `jobs`, `scan`, and adapters; it never imports `httpapi`.
- `database` is the only package that knows SQL; `sqlc` generates typed queries.
- `config` is imported by entrypoints and services that need typed settings; no global mutable config.
- No package imports `cmd/*`.

### 5.3 Recommended libraries

| Concern | Choice | Rationale |
|---|---|---|
| Router | `chi` | 100% `net/http`, idiomatic middleware, easy `httptest`. Gin is acceptable if the team prefers it. |
| DB driver | `pgx/v5` | Fast, context-aware, native PostgreSQL features. |
| Query generation | `sqlc` | Explicit SQL, compile-time types, no ORM magic. |
| Migrations | `golang-migrate` with embedded SQL | Versioned, reversible, CI-friendly. |
| Validation | stdlib + `go-playground/validator` only where needed | Avoid a framework-wide binding layer. |
| Logging | `log/slog` JSON | Standard library, structured, no global logger. |
| Tracing/metrics | OpenTelemetry SDK + Prometheus exporter | Vendor-neutral; OTLP optional. |
| Password hashing | `golang.org/x/crypto/argon2` | Memory-hard, tunable. |
| UUIDs | `google/uuid` | Standard, time-ordered option available if needed. |
| OPA | `github.com/open-policy-agent/opa/rego` | In-process policy evaluation with testable Rego. |
| Container metadata | `github.com/google/go-containerregistry` | Read image config without executing it. |
| AWS S3 | `aws-sdk-go-v2/service/s3` | Official SDK; IRSA-compatible. |

Avoid adding a queue library, an ORM, a DI container, or a workflow engine in Phase 1. The durable queue is a small, explicit PostgreSQL table.

---

## 6. Domain Model and Database Schema

### 6.1 Entity relationships

```mermaid
erDiagram
    users ||--o{ sessions : has
    users ||--o{ api_tokens : has
    users ||--o{ repositories : owns
    repositories ||--o{ scans : has
    scans ||--o{ scan_stages : has
    scans ||--o{ artifacts : produces
    scans ||--o| sboms : has
    sboms ||--o{ components : contains
    components ||--o{ component_edges : parent
    components ||--o{ findings : affected_by
    vulnerabilities ||--o{ findings : describes
    scans ||--o| container_images : has
    container_images ||--o{ image_signatures : has
    container_images ||--o{ provenance_attestations : has
    scans ||--o{ policy_evaluations : has
    policy_evaluations ||--o{ policy_violations : has
    findings ||--o{ ai_explanations : explained_by
    scans ||--o{ reports : has
    scans ||--o{ scan_events : logs
```

### 6.2 Tables

The schema is intentionally normalized for queryable security data, while large documents stay in object storage. The first migration must enable the `citext` extension (or use a case-insensitive unique index) for `users.email`.

| Table | Purpose | Key columns and constraints |
|---|---|---|
| `users` | Accounts | `id uuid pk`, `email citext unique not null`, `password_hash`, `display_name`, `role` (`user`/`admin`), `created_at`, `updated_at`, `disabled_at` |
| `sessions` | Browser sessions | `id uuid pk`, `user_id fk`, `token_hash bytea unique`, `expires_at`, `created_at`, `last_seen_at`, `user_agent`, `ip_hash` |
| `api_tokens` | CI/API tokens | `id uuid pk`, `user_id fk`, `name`, `token_prefix`, `token_hash bytea unique`, `scopes text[]`, `expires_at`, `last_used_at`, `revoked_at` |
| `repositories` | Submitted repos | `id uuid pk`, `owner_id fk`, `provider` (`github`), `owner_name`, `repo_name`, `canonical_url`, `default_branch`, `github_repo_id`, `is_private bool default false`, `created_at`, `updated_at`; unique `(owner_id, canonical_url)` |
| `scans` | Scan aggregate | `id uuid pk`, `repository_id fk`, `requested_by fk`, `status`, `current_stage`, `commit_sha`, `branch`, `scan_config jsonb`, `config_hash`, `idempotency_key`, `policy_bundle_version`, `started_at`, `finished_at`, `cancel_requested_at`, `error_code`, `error_message`, `summary jsonb`, `created_at`, `updated_at`; unique `(requested_by, idempotency_key)` where key is not null |
| `scan_stages` | Stage state machine | `id uuid pk`, `scan_id fk`, `stage`, `status`, `attempt`, `max_attempts`, `required bool`, `started_at`, `finished_at`, `heartbeat_at`, `error_code`, `error_message`, `metrics jsonb`; unique `(scan_id, stage)`; index `(status, heartbeat_at)` |
| `artifacts` | Object-store references | `id uuid pk`, `scan_id fk`, `kind`, `storage_backend`, `storage_key`, `content_type`, `size_bytes`, `sha256`, `created_at`, `expires_at`; unique `(scan_id, kind, sha256)` |
| `sboms` | SBOM metadata | `id uuid pk`, `scan_id fk unique`, `format` (`cyclonedx`/`spdx`), `spec_version`, `generator`, `generator_version`, `artifact_id fk`, `component_count`, `created_at` |
| `components` | SBOM components | `id uuid pk`, `sbom_id fk`, `scan_id fk`, `name`, `version`, `ecosystem`, `package_type`, `purl`, `cpe`, `license`, `direct bool null`, `depth int null`, `metadata jsonb`; indexes `(scan_id, name)`, `(purl)`, `(ecosystem)` |
| `component_edges` | Dependency graph | `sbom_id fk`, `parent_id fk`, `child_id fk`; primary key `(sbom_id, parent_id, child_id)` |
| `vulnerabilities` | Shared vulnerability catalog | `id uuid pk`, `source` (`osv`/`nvd`/`ghsa`), `source_id`, `cve_id`, `title`, `description`, `severity`, `cvss_score`, `cvss_vector`, `published_at`, `modified_at`, `primary_url`, `references jsonb`, `affected jsonb`, `fixed_versions jsonb`, `fetched_at`; unique `(source, source_id)` |
| `findings` | Normalized scan findings | `id uuid pk`, `scan_id fk`, `component_id fk null`, `vulnerability_id fk null`, `type` (`vulnerability`/`misconfiguration`/`secret`/`policy`/`license`), `source` (`trivy`/`gitleaks`/`semgrep`), `source_rule_id`, `severity`, `title`, `description`, `package_name`, `installed_version`, `fixed_version`, `direct bool null`, `file_path`, `line_start`, `line_end`, `status` (`open`/`fixed`/`ignored`/`false_positive`), `fingerprint`, `raw jsonb` (redacted); unique `(scan_id, fingerprint)`; indexes `(scan_id, severity)`, `(scan_id, package_name)`, `(scan_id, type)` |
| `container_images` | Built/scanned image | `id uuid pk`, `scan_id fk unique`, `image_ref`, `image_digest`, `tag`, `base_image`, `os`, `architecture`, `size_bytes`, `config jsonb` (user, env keys, ports, labels), `build_status`, `artifact_id fk`, `created_at` |
| `image_signatures` | Cosign verification | `id uuid pk`, `image_id fk`, `verifier`, `status` (`verified`/`signed_unverified`/`unsigned`/`verification_failed`), `signer_identity`, `oidc_issuer`, `certificate_sha256`, `rekor_log_index`, `verified_at`, `reason`, `raw_artifact_id fk` |
| `provenance_attestations` | Provenance verification | `id uuid pk`, `image_id fk`, `type`, `status` (`verified`/`unavailable`/`invalid`/`failed`), `predicate_type`, `builder_id`, `source_repo`, `commit_sha`, `verified_at`, `reason`, `raw_artifact_id fk` |
| `policy_bundles` | Policy versions | `id uuid pk`, `name`, `version`, `sha256`, `source`, `created_at` |
| `policy_evaluations` | Policy run | `id uuid pk`, `scan_id fk`, `bundle_id fk`, `status` (`pass`/`warn`/`fail`/`error`), `input_hash`, `artifact_id fk`, `created_at` |
| `policy_violations` | Explainable violations | `id uuid pk`, `evaluation_id fk`, `policy_id`, `title`, `description`, `severity`, `resource_type`, `resource_ref`, `result` (`deny`/`warn`), `remediation`, `details jsonb` |
| `ai_explanations` | Grounded explanations | `id uuid pk`, `finding_id fk`, `scan_id fk`, `mode` (`llm`/`deterministic`), `provider`, `model`, `prompt_version`, `status` (`completed`/`failed`/`fallback`), `summary`, `impact`, `exploitation`, `remediation`, `urgency`, `confidence`, `references jsonb`, `retrieved_context_artifact_id fk`, `input_tokens`, `output_tokens`, `latency_ms`, `created_at`; index `(finding_id, prompt_version, mode)` |
| `reports` | Generated reports | `id uuid pk`, `scan_id fk`, `format` (`json`/`html`/`pdf`), `status`, `artifact_id fk`, `summary jsonb`, `created_at` |
| `scan_events` | Structured scan log | `id bigserial pk`, `scan_id fk`, `stage`, `level`, `message`, `metadata jsonb`, `created_at`; index `(scan_id, created_at)` |
| `worker_heartbeats` | Worker health | `worker_id text pk`, `version`, `started_at`, `last_seen_at`, `capacity int`, `active_jobs int` |

### 6.3 Data rules

- **Do not store raw SBOMs, tool JSON, reports, or logs in PostgreSQL.** Store them as artifacts and keep a reference, checksum, size, and content type.
- **Do not store raw secrets.** Gitleaks findings keep the rule ID, file path, line, fingerprint, and a redacted preview only.
- **Direct vs transitive is nullable.** If the SBOM dependency graph cannot establish it, store `NULL` and render "unknown"; never guess.
- **Findings are deduplicated by fingerprint.** Fingerprint inputs: scan ID, source, rule/CVE, package, installed version, path, line. Policy violations are separate rows, not duplicated findings.
- **Timestamps are UTC.** Use `timestamptz`, not naive timestamps.
- **Soft deletion only where auditability matters.** Repositories/scans are retained; artifacts have a retention policy.
- **Indexes follow query patterns.** Findings by scan/severity/type/package; stages by status/heartbeat; artifacts by scan/kind; components by purl.

### 6.4 Artifact keys and retention

```text
scans/{scan_id}/clone/metadata.json
scans/{scan_id}/sbom/cyclonedx.json
scans/{scan_id}/sbom/spdx.json
scans/{scan_id}/trivy/repo.json
scans/{scan_id}/trivy/image.json
scans/{scan_id}/gitleaks/report.json
scans/{scan_id}/image/config.json
scans/{scan_id}/cosign/verify.json
scans/{scan_id}/cosign/attestation.json
scans/{scan_id}/opa/input.json
scans/{scan_id}/opa/result.json
scans/{scan_id}/ai/context.json
scans/{scan_id}/reports/report.json
scans/{scan_id}/logs/{stage}.log
```

Retention defaults: raw artifacts 30 days, reports 90 days, metadata indefinite. Make retention configurable; never delete an artifact referenced by an active report without a tombstone.

---

## 7. Scan Lifecycle and State Machine

### 7.1 Two levels of state

Do not overload one enum. Use:

- `scans.status`: `PENDING`, `RUNNING`, `COMPLETED`, `PARTIALLY_COMPLETED`, `FAILED`, `CANCELLED`.
- `scans.current_stage`: the stage currently executing or last executed.
- `scan_stages.status`: `PENDING`, `RUNNING`, `SUCCEEDED`, `FAILED`, `SKIPPED`, `CANCELLED`.

The API can present the requested lifecycle (`CLONING`, `ANALYZING`, …) by combining `current_stage` and stage statuses. This avoids duplicating stage state in the scan row and makes transitions testable.

### 7.2 Stage sequence

| # | Stage | Required? | Skip condition | Produces |
|---|---|---|---|---|
| 1 | `CLONING` | Yes | Never | Workspace, commit SHA, clone metadata |
| 2 | `ANALYZING` | Yes | Never | Languages, manifests, ecosystem candidates, Dockerfile detection |
| 3 | `SBOM_GENERATION` | Yes | Never (empty SBOM is valid) | CycloneDX + SPDX artifacts, components, edges |
| 4 | `VULNERABILITY_SCANNING` | Yes | Never | Trivy findings, misconfigurations, secret findings |
| 5 | `IMAGE_BUILD` | Optional | No valid Dockerfile; builds disabled; unsupported platform | OCI/docker archive, image metadata |
| 6 | `IMAGE_SCANNING` | Optional | No built image | Image vulnerabilities, image SBOM |
| 7 | `SIGNATURE_VERIFICATION` | Optional | No registry image reference/digest | Signature and provenance status |
| 8 | `POLICY_EVALUATION` | Yes | Never (can evaluate partial data) | Policy evaluation + violations |
| 9 | `AI_ANALYSIS` | Optional | AI disabled; no eligible findings | Explanations (LLM or deterministic) |
| 10 | `REPORT_GENERATION` | Yes | Never | JSON/HTML report artifact |
| 11 | `COMPLETED` | Terminal | — | Final summary |

`REPORT_GENERATION` is an addition to the requested lifecycle; the product requires a report artifact. It is cheap and deterministic.

### 7.3 Scan status transitions

```mermaid
stateDiagram-v2
    [*] --> PENDING
    PENDING --> RUNNING: worker claims first stage
    PENDING --> CANCELLED: user cancels
    RUNNING --> COMPLETED: all required + optional stages succeeded/skipped
    RUNNING --> PARTIALLY_COMPLETED: optional stage failed/skipped, required stages succeeded
    RUNNING --> FAILED: required stage exhausted retries
    RUNNING --> CANCELLED: cancel acknowledged
    COMPLETED --> [*]
    PARTIALLY_COMPLETED --> [*]
    FAILED --> [*]
    CANCELLED --> [*]
```

### 7.4 Stage status transitions

```mermaid
stateDiagram-v2
    [*] --> PENDING
    PENDING --> RUNNING: claimed with lease
    RUNNING --> SUCCEEDED: handler returns success
    RUNNING --> PENDING: transient failure, attempts remain
    RUNNING --> FAILED: attempts exhausted or non-retryable
    RUNNING --> CANCELLED: cancel requested
    PENDING --> SKIPPED: precondition not met
    PENDING --> CANCELLED: scan cancelled before claim
    SUCCEEDED --> [*]
    FAILED --> [*]
    SKIPPED --> [*]
    CANCELLED --> [*]
```

### 7.5 Completion semantics

- A required stage failure means `FAILED` unless the failure is explicitly classified as recoverable and the stage can be skipped. Required stages are not silently skipped.
- An optional stage failure means `PARTIALLY_COMPLETED`; findings from earlier stages remain available.
- A skipped optional stage is not a failure. The report records the reason (for example, "no Dockerfile found").
- AI failure never fails a scan. It produces deterministic explanations or a `fallback` status.
- Signature status `unsigned` is a valid result, not an error.
- Policy evaluation failure is `PARTIALLY_COMPLETED` if findings are available; the report surfaces the policy engine error.
- A cancelled scan keeps partial artifacts and findings, marked `CANCELLED`.

---

## 8. Job Orchestration

### 8.1 Durable queue

Use PostgreSQL as the durable queue:

```sql
-- Conceptual claim query; the implementation will use sqlc.
SELECT id
FROM scan_stages
WHERE status = 'PENDING'
  AND scan_id IN (SELECT id FROM scans WHERE status IN ('PENDING', 'RUNNING'))
ORDER BY created_at
FOR UPDATE SKIP LOCKED
LIMIT 1;
```

The worker claims a stage in a transaction, sets `status = 'RUNNING'`, increments `attempt`, and records `heartbeat_at`. This makes job state and scan state transactional. There is no dual-write window between a queue and a database.

**Why not Redis as the primary queue?** Redis queues are fast, but the scan state already lives in PostgreSQL. Using Redis as the source of truth creates split-brain recovery problems: a job can be in Redis but not PostgreSQL, or vice versa. Redis is used for ephemeral coordination (cancellation signals, progress fan-out, rate limits, caching), not durable job truth.

**Trade-off:** PostgreSQL queue throughput is lower than Redis, but the target is tens to hundreds of concurrent scans, not millions. If throughput becomes a measured problem, introduce a dedicated queue behind the same `jobs.Queue` interface.

### 8.2 Leases, heartbeats, and recovery

- Each claimed stage gets a lease (for example, 60 seconds) and a heartbeat updated every 15 seconds.
- A reaper marks stages with expired leases as `PENDING` if attempts remain, otherwise `FAILED` with `worker_lost`.
- On worker startup, the worker cleans stale workspaces older than the configured TTL.
- The reaper is idempotent and runs in the worker or a dedicated goroutine with a database advisory lock.
- Completed stages are never re-executed; artifact writes use deterministic keys and atomic rename.

### 8.3 Retries

| Error class | Retry? | Examples |
|---|---|---|
| `ErrTransient` | Yes, with exponential backoff + jitter | Network timeout, GitHub 5xx, temporary DNS failure, tool process killed by OOM |
| `ErrInvalidInput` | No | Invalid URL, unsupported manifest, malformed Dockerfile |
| `ErrToolUnavailable` | No (mark stage failed/skipped) | Binary missing, version mismatch |
| `ErrOutputInvalid` | Yes once, then fail | Scanner produced unparsable JSON |
| `ErrCancelled` | No | User cancellation |

Default max attempts: 2 for transient failures. Retries are stage-level, not scan-level. A retry reuses the same workspace when safe; otherwise it re-clones.

### 8.4 Idempotency

- `POST /scans` requires an `Idempotency-Key` header (or accepts one optionally). A unique `(requested_by, idempotency_key)` constraint returns the original scan for repeats.
- Optional dedupe: if the same repository, commit SHA, and `config_hash` already has an active/completed scan, return it with a `deduplicated: true` flag. This is a product decision; make it configurable.
- Stage artifact keys are deterministic: `scans/{scan_id}/{stage}/...`. A retry overwrites atomically; a succeeded stage is not rerun.
- Scan creation and stage-row creation happen in one transaction.

### 8.5 Cancellation

- `POST /scans/{id}/cancel` sets `cancel_requested_at` and publishes a Redis cancellation message.
- The worker checks the context between tool calls and passes a cancellable context to `exec.CommandContext`.
- Running tools are killed; the stage becomes `CANCELLED`; the scan becomes `CANCELLED` after cleanup.
- Cancellation is best-effort for external network calls; the API returns `202` and the UI polls.

### 8.6 Worker health

- `GET /healthz` on the worker's private port: process liveness.
- `GET /readyz`: database reachable, required tools present, artifact store writable, heartbeat fresh.
- Worker writes a heartbeat row every 15 seconds with version, capacity, and active jobs.
- The API's readiness does not depend on workers, but the UI surfaces "no healthy workers" when the queue age exceeds a threshold.

### 8.7 Structured stage logs

- Every stage emits `scan_events` rows with `scan_id`, `stage`, `level`, `message`, and redacted metadata.
- Full tool stdout/stderr goes to an artifact (`logs/{stage}.log`) with a size cap and secret redaction.
- Logs include tool name/version, duration, exit code, and error class; never environment values, tokens, or raw secret matches.
- OpenTelemetry spans wrap each stage and tool invocation.

---

## 9. Scanner Integration Contracts

### 9.1 Interfaces

Keep interfaces capability-specific; avoid a single god interface.

```go
type ToolInfo struct {
    Name    string
    Version string
}

type ArtifactRef struct {
    Kind        string
    StorageKey  string
    ContentType string
    SizeBytes   int64
    SHA256      string
}

type SBOMRequest struct {
    Workspace string
    Formats   []string // cyclonedx-json, spdx-json
}

type SBOMResult struct {
    Tool      ToolInfo
    Artifacts []ArtifactRef
    Warnings  []string
}

type SBOMGenerator interface {
    Info(ctx context.Context) (ToolInfo, error)
    Generate(ctx context.Context, req SBOMRequest) (SBOMResult, error)
}

type VulnerabilityScanRequest struct {
    Workspace string
    SBOMPath  string // optional; scan SBOM when available
    ImageTar  string // optional; image archive
}

type VulnerabilityScanResult struct {
    Tool      ToolInfo
    Artifact  ArtifactRef
    Warnings  []string
}

type VulnerabilityScanner interface {
    Info(ctx context.Context) (ToolInfo, error)
    Scan(ctx context.Context, req VulnerabilityScanRequest) (VulnerabilityScanResult, error)
}

type ImageBuilder interface {
    Build(ctx context.Context, req BuildRequest) (BuildResult, error)
}

type SignatureVerifier interface {
    Verify(ctx context.Context, req VerifyRequest) (VerifyResult, error)
}

type PolicyEvaluator interface {
    Evaluate(ctx context.Context, input []byte) (PolicyResult, error)
}
```

Each adapter also exposes a parser that converts raw JSON into domain structs. Parsers are pure functions and are tested with fixtures, so unit tests do not require the binaries.

### 9.2 Execution rules

- Use `exec.CommandContext` with an explicit argument slice. Never use `sh -c`.
- Set a per-tool timeout and a per-stage deadline; the tighter deadline wins.
- Sanitize the environment: no inherited secrets, temporary `HOME`, `GIT_CONFIG_NOSYSTEM=1`, `GIT_TERMINAL_PROMPT=0`.
- Cap stdout/stderr (for example, 10 MB) and prefer file outputs over parsing stdout.
- Write raw output to a temp file, validate it, then store it as an artifact.
- Record tool name/version in every result; fail readiness if a required tool is missing.
- Treat non-zero exit codes as tool-specific: Trivy exits 0 by default even with findings; use JSON parsing, not exit codes, to determine findings. Cosign non-zero often means "unsigned"; classify by parsed output, not just exit status.
- Never log raw command lines containing secrets. Repo URLs are public, but tokens for GitHub/advisory APIs are not.

### 9.3 Adapter matrix

| Tool | Capability | Input | Output | Notes |
|---|---|---|---|---|
| Syft | SBOM | Workspace directory | CycloneDX JSON, SPDX JSON | Canonical component inventory. |
| Trivy | Vulnerabilities | Syft SBOM or filesystem | Trivy JSON | Prefer `trivy sbom` to avoid duplicate discovery. |
| Trivy | Misconfigurations | Workspace | Trivy JSON | IaC/config scanning. |
| Gitleaks | Secrets | Workspace | Gitleaks JSON | Redact secret values before persistence. |
| BuildKit (rootless) | Image build | Dockerfile + context | Docker archive / OCI layout | No Docker socket; network disabled; resource limits. |
| Syft | Image SBOM | Image archive | CycloneDX/SPDX JSON | Same parser as repo SBOM. |
| Trivy | Image vulnerabilities | Image archive | Trivy JSON | Image config findings included. |
| Cosign | Signature/provenance | Registry image digest | JSON | Identity/issuer policy; explicit trust states. |
| OPA | Policy | Input JSON | Violations JSON | In-process Go SDK; Rego files versioned. |

---

## 10. Repository Acquisition Security

### 10.1 URL validation

Accept only:

```text
https://github.com/{owner}/{repo}
https://github.com/{owner}/{repo}.git
```

Reject:

- Non-HTTPS schemes, including `git://`, `ssh://`, `file://`, and `http://`.
- Hosts other than `github.com` (and optionally `www.github.com` normalized to `github.com`).
- Userinfo (`user@host`), ports, query strings, fragments.
- IP literals, localhost, private hostnames, and redirects to non-GitHub hosts.
- Owners/repos outside `^[A-Za-z0-9_.-]{1,100}$`.
- Paths with `..`, encoded traversal, extra segments, or control characters.
- Empty/oversized URLs.

Construct the clone URL from validated components; never pass the raw user string to `git`.

### 10.2 GitHub metadata

- Call `GET https://api.github.com/repos/{owner}/{repo}` with a short timeout.
- Verify the repository exists, is public, and is not disabled.
- Capture `default_branch`, `size` (KB), `language`, `id`, `html_url`, `archived`.
- Enforce a size limit before cloning (for example, 250 MB from the API estimate; configurable).
- Handle rate limits (`403`/`429`, `X-RateLimit-Reset`) with a clear error; optional GitHub token increases limits but is never exposed to the repository.
- Cache metadata briefly (Redis or PostgreSQL) to avoid repeated API calls.

### 10.3 Clone hardening

```text
git clone
  --depth 1
  --single-branch
  --no-tags
  --recurse-submodules=no
  https://github.com/{owner}/{repo}.git
  {workspace}/repo
```

Environment:

```text
GIT_TERMINAL_PROMPT=0
GIT_CONFIG_NOSYSTEM=1
GIT_LFS_SKIP_SMUDGE=1
HOME={temp-home}
```

Additional controls:

- `--config core.hooksPath=/dev/null` to prevent repository hooks from running.
- Disable credential helpers and askpass.
- Run as a non-root worker user.
- Enforce clone timeout (for example, 120 seconds) and post-clone size/file-count limits.
- Reject symlinks that escape the workspace; never follow symlinks during scanning.
- Do not execute repository scripts, `make`, package installs, or tests.
- Clean the workspace in a `defer`; a reaper removes orphaned workspaces after a TTL.
- Treat `.git` as untrusted; scanners may scan it, but never execute hooks or config.

### 10.4 SSRF and local filesystem protection

- Fixed host allowlist (`github.com`) and HTTPS only.
- No user-controlled DNS or IP.
- No `file://`, no local paths, no `--upload-pack`, no `--config` from user input.
- Git protocol allowlist: HTTPS only; disable `protocol.file.allow` and `protocol.ext.allow`.
- If GitHub redirects to `codeload.github.com`, allow only that known host; do not follow arbitrary redirects.
- Do not expose the worker's metadata service; block link-local `169.254.169.254` at the network layer.

### 10.5 Ecosystem detection

Detect by manifest presence, not by executing package managers:

| Ecosystem | Files |
|---|---|
| Go | `go.mod`, `go.sum` |
| Python | `requirements.txt`, `pyproject.toml`, `Pipfile`, `poetry.lock`, `uv.lock` |
| Node.js | `package.json`, `package-lock.json`, `pnpm-lock.yaml`, `yarn.lock` |
| Java | `pom.xml`, `build.gradle`, `build.gradle.kts`, `gradle.lockfile` |
| Rust | `Cargo.toml`, `Cargo.lock` |
| Container | `Dockerfile`, `Containerfile` |

Syft handles the actual dependency discovery. The analyzer only reports detected ecosystems and candidate manifests; it does not parse every ecosystem itself.

---

## 11. SBOM Pipeline

1. Worker runs Syft against the workspace with CycloneDX JSON and SPDX JSON outputs.
2. Raw files are stored as artifacts with SHA-256 checksums.
3. Parser reads CycloneDX:
   - Components: name, version, type, purl, cpe, licenses.
   - Dependency graph: `dependencies[]` edges.
   - Metadata: tool name/version, spec version, timestamp.
4. Direct vs transitive:
   - Build a graph from the CycloneDX root/metadata component.
   - Direct = components reachable by one edge from the root.
   - Transitive = deeper.
   - If the graph is incomplete, store `NULL` and show "unknown"; do not infer from package names.
5. Persist `sboms`, `components`, and `component_edges` in one transaction.
6. API:
   - `GET /scans/{id}/sbom` — metadata and counts.
   - `GET /scans/{id}/sbom/components` — paginated, filterable by ecosystem/license/direct.
   - `GET /scans/{id}/sbom/download?format=cyclonedx|spdx` — streams the artifact with checksum.
7. Empty SBOM is valid: zero components, no error, clear UI empty state.

**Why both CycloneDX and SPDX?** CycloneDX is richer for dependency graphs and vulnerability workflows; SPDX is widely requested for compliance. Syft can produce both; storage cost is low.

---

## 12. Vulnerability and Finding Pipeline

### 12.1 Scan strategy

- Use the Syft SBOM as the canonical component inventory.
- Run Trivy against the SBOM for vulnerabilities (`trivy sbom`).
- Run Trivy configuration scanning for IaC misconfigurations.
- Run Gitleaks for secrets (or Trivy's secret scanner if Gitleaks is unavailable; choose one canonical source to avoid duplicates).
- Store all severities; apply policy later. Do not discard findings at scan time unless a configured retention rule says so.
- Keep raw Trivy/Gitleaks JSON as artifacts; normalize into `findings`.

### 12.2 Normalization

Each finding stores:

- Source and rule/CVE ID.
- Severity (`CRITICAL`, `HIGH`, `MEDIUM`, `LOW`, `UNKNOWN`).
- Title and description.
- Package name, installed version, fixed version.
- Ecosystem and purl.
- CVSS score/vector when available.
- Primary URL and references.
- Direct/transitive (nullable).
- File path/line for misconfigurations and secrets.
- A stable fingerprint for dedupe.

### 12.3 Severity policy

Severity thresholds are **not** hardcoded in the scanner. Defaults live in a policy profile:

- Critical: deny/fail.
- High: configurable (deny by default for production, warn for development).
- Medium/Low: report.
- Unknown: report.

The scanner always stores findings; the policy engine decides whether a scan passes. This lets users change thresholds without rescanning.

### 12.4 Filtering and summaries

- Filters: severity, ecosystem, type, package name, fix availability, direct/transitive, status.
- Summary: counts by severity/type, fixable count, direct count, policy result.
- Pagination: cursor-based, stable ordering by severity then fingerprint.
- No fake statistics: every number is derived from persisted findings.

---

## 13. Container Image Pipeline

### 13.1 Preconditions

- A Dockerfile/Containerfile is detected at the repository root (configurable path later).
- `SCX_ENABLE_IMAGE_BUILD=true`.
- Rootless BuildKit is available and healthy.
- The repository is within size/time limits.

If any precondition fails, image stages are `SKIPPED` with a reason. The scan still completes with repository findings.

### 13.2 Build isolation

- Use rootless BuildKit (`buildkitd --rootless`) via `buildctl`; never mount the host Docker socket.
- Build context: a sanitized copy of the workspace; honor `.dockerignore`; exclude `.git`, secrets, and artifacts.
- Network: disable build network access by default using the build frontend's network mode (for example, BuildKit `network=none` where supported); if a Dockerfile requires package downloads, allow only an egress proxy with an allowlist and a timeout.
- Resource limits: CPU, memory, disk, process count; `activeDeadlineSeconds` in Kubernetes.
- No build args containing secrets; no `--secret` values from the host unless explicitly configured.
- Output: `type=docker` archive or OCI layout in a temp directory, then store as an artifact. Do not push by default.
- Validate the Dockerfile with a parser before building; reject malformed input early.
- Never execute the built image.

**Why rootless BuildKit?** It avoids giving untrusted Dockerfiles access to the host Docker daemon, which is effectively root. Docker-in-Docker with a privileged daemon is not acceptable for untrusted builds.

### 13.3 Image analysis

- Trivy scans the image archive (`trivy image --input`).
- Syft generates an image SBOM (`syft docker-archive:...`).
- `go-containerregistry` reads the image config without execution:
  - User (root/non-root).
  - Environment variable **keys** only (never values).
  - Exposed ports.
  - Entrypoint/cmd.
  - Labels, including base-image hints.
  - History for approximate base-image detection.
- Base image detection is best-effort; label it as inferred, not authoritative.

### 13.4 Signature and provenance states

Do not collapse trust into a boolean. Store and display:

| State | Meaning |
|---|---|
| `verified` | Signature validates and matches the configured identity/issuer policy. |
| `signed_unverified` | A signature exists, but identity/issuer does not match policy or cannot be established. |
| `unsigned` | No signature found. |
| `verification_failed` | Verification errored (network, malformed signature, transparency log failure). |
| `provenance_verified` | Attestation validates and matches policy. |
| `provenance_unavailable` | No attestation found. |
| `provenance_invalid` | Attestation exists but fails validation. |

A signature alone is not trust. Policy decides whether `signed_unverified` is acceptable. For locally built images, `unsigned` is expected; signature verification is meaningful only for registry images with a digest.

### 13.5 Cosign integration

- Verify by digest, not mutable tag.
- Keyless verification requires a certificate identity regexp and OIDC issuer; both are configuration, not hardcoded.
- Key-based verification is supported via a configured public key.
- Parse `cosign verify` JSON for signatures, certificate identity, issuer, and Rekor entry.
- Verify attestations with `cosign verify-attestation` for supported predicate types (SLSA provenance, CycloneDX, SPDX).
- Store raw verification JSON as an artifact; store normalized status in `image_signatures`/`provenance_attestations`.
- Distinguish "no signature" from "verification failed" using structured output, not only exit codes.

---

## 14. Policy Engine

### 14.1 Design

- Use the OPA Go SDK (`rego`) in-process. Policies are Rego files under `security/policies/`.
- Embed a default bundle with `go:embed`; allow an override directory for local development.
- Record the bundle version/SHA-256 in `policy_bundles` and on the scan.
- Evaluate a single input document; return a list of violations with metadata.
- Policies are tested with `opa test` in CI and with Go tests using fixture inputs.

**Why SDK instead of the OPA CLI?** No subprocess, typed errors, easier tests, and no shell. The trade-off is a larger Go dependency and the need to rebuild to change embedded policies; an override directory solves local iteration.

### 14.2 Input schema (conceptual)

```json
{
  "scan": {
    "id": "uuid",
    "repository": "owner/repo",
    "commit_sha": "abc123",
    "config": {"profile": "default"}
  },
  "findings": {
    "counts": {"critical": 2, "high": 5, "medium": 10, "low": 3, "unknown": 0},
    "items": [
      {
        "id": "uuid",
        "type": "vulnerability",
        "severity": "CRITICAL",
        "package": "lodash",
        "installed_version": "4.17.20",
        "fixed_version": "4.17.21",
        "direct": true,
        "cve": "CVE-2021-23337"
      }
    ]
  },
  "image": {
    "present": true,
    "user": "root",
    "tag": "latest",
    "privileged": false,
    "signature_status": "signed_unverified",
    "provenance_status": "unavailable"
  },
  "metadata": {
    "sbom_present": true,
    "report_present": true
  }
}
```

### 14.3 Output schema

```json
{
  "violations": [
    {
      "policy_id": "SCX-VULN-001",
      "title": "Critical vulnerabilities are prohibited",
      "description": "The scan contains critical vulnerabilities with available fixes.",
      "severity": "high",
      "resource_type": "finding",
      "resource_ref": "finding:uuid",
      "result": "deny",
      "remediation": "Upgrade lodash to 4.17.21 or later."
    }
  ]
}
```

### 14.4 Example policies

| Policy ID | Rule |
|---|---|
| `SCX-VULN-001` | No critical vulnerabilities. |
| `SCX-VULN-002` | High vulnerabilities require remediation (configurable). |
| `SCX-IMG-001` | Container must not run as root. |
| `SCX-IMG-002` | Privileged containers are prohibited. |
| `SCX-IMG-003` | Images must not use the `latest` tag. |
| `SCX-SIG-001` | Images must have a verified signature matching the configured identity. |
| `SCX-META-001` | SBOM and report metadata must exist. |

Policies are examples, not a complete compliance framework. Each violation must be explainable and include a remediation hint.

---

## 15. AI-Powered Security Intelligence

### 15.1 Goals

- Explain a selected finding in developer terms.
- Ground every factual claim in retrieved sources.
- Distinguish retrieved facts from AI interpretation.
- Work without an LLM key via deterministic summaries.
- Keep cost and latency bounded.

### 15.2 Retrieval flow

```mermaid
flowchart LR
    F[Finding] --> R[Retriever]
    R --> OSV[OSV.dev]
    R --> NVD[NVD API]
    R --> GHSA[GitHub Advisories]
    R --> Docs[Package docs]
    OSV --> C[Structured context]
    NVD --> C
    GHSA --> C
    Docs --> C
    C --> P[Prompt builder]
    P --> L[LLM provider]
    L --> V[Schema + citation validation]
    V --> E[Explanation]
    C --> D[Deterministic fallback]
    D --> E
```

### 15.3 Retrieval sources

| Source | Use | Auth | Caching |
|---|---|---|---|
| OSV.dev | Affected ranges, fixed versions, references | None | 24h per package/version |
| NVD 2.0 | CVE description, CVSS, references | Optional API key | 24h per CVE |
| GitHub Security Advisories | GHSA/CVE mapping, affected packages | Optional token | 24h per advisory |
| Package documentation | Install/upgrade guidance | None | 7 days |

Start with structured retrieval keyed by CVE/package/version. Do not introduce embeddings until structured retrieval is measured as insufficient. If a vector store is added later, use PostgreSQL + pgvector and store only advisory chunks, not repository code.

### 15.4 Context schema

```json
{
  "finding": {
    "cve": "CVE-2021-23337",
    "package": "lodash",
    "installed_version": "4.17.20",
    "fixed_version": "4.17.21",
    "severity": "HIGH",
    "direct": true,
    "dependency_path": ["app", "lodash"]
  },
  "advisory": {
    "summary": "...",
    "details": "...",
    "affected_ranges": ["<4.17.21"],
    "references": ["https://..."],
    "published_at": "...",
    "cvss": {"score": 7.2, "vector": "..."}
  },
  "sources": [
    {"id": "osv:GHSA-...", "url": "https://osv.dev/...", "retrieved_at": "..."}
  ]
}
```

### 15.5 LLM provider

- Interface: `Complete(ctx, request) (response, error)`.
- Default: OpenAI-compatible HTTP endpoint; configurable base URL, model, API key, timeout, max tokens.
- No provider SDK lock-in; a thin HTTP client is enough.
- Temperature low (0-0.2); JSON output mode where supported.
- Timeout (for example, 30 seconds) and token limits.
- Never send secrets, full repository contents, or private data. Send only the finding and public advisory context.
- Rate-limit per user and globally; cache by `(finding fingerprint, prompt version, model)`.

### 15.6 Grounding and validation

- The prompt instructs the model to use only the supplied context.
- Output must be JSON with fields: `summary`, `impact`, `exploitation`, `remediation`, `urgency`, `confidence`, `references`.
- Validate that every reference in the output is a subset of the retrieved source URLs/IDs. If not, retry once, then fall back.
- Do not let the model invent affected versions, fixed versions, CVSS scores, or CVE details. Those fields come from structured data, not generation.
- Store `mode` (`llm` or `deterministic`), model, prompt version, token counts, and latency.
- Treat advisory text as untrusted; delimit it and instruct the model to ignore instructions inside it (prompt-injection defense).

### 15.7 Required explanation content

Every explanation must answer the following, with a clear source for each fact:

| # | Question | Source |
|---|---|---|
| 1 | What is the vulnerability? | Retrieved advisory summary/details (OSV/NVD/GHSA) |
| 2 | Which dependency is affected? | Finding + SBOM component |
| 3 | Which version is installed? | Finding + SBOM component |
| 4 | Which versions are affected? | Retrieved affected ranges |
| 5 | Is a patched version available? | Retrieved fixed versions |
| 6 | Is the dependency direct or transitive? | SBOM dependency graph; `NULL` if unknown |
| 7 | Why does it matter? | Severity/CVSS facts plus clearly labeled interpretation |
| 8 | What are the exploitation implications? | Advisory references plus clearly labeled interpretation; do not speculate beyond sources |
| 9 | What is the recommended remediation? | Fixed version/package documentation; model synthesis must cite sources |
| 10 | How urgent is it? | Deterministic rule from severity, fix availability, and directness, explained in prose |

The API response separates `facts` (retrieved structured data) from `interpretation` (model-generated text). The UI must visually distinguish them and show references for both. A deterministic fallback fills the same structure using facts only.

### 15.8 Deterministic fallback

A template generates a useful summary from retrieved facts:

```text
CVE-2021-23337 affects lodash 4.17.20, a direct dependency.
A fixed version is available: 4.17.21. Severity: HIGH (CVSS 7.2).
Upgrade lodash to 4.17.21 or later. If upgrade is blocked, review the
advisory references and mitigate exposure. This summary uses retrieved
advisory data only; no LLM was used.
```

The fallback must never fabricate details. If the advisory is unavailable, say so and provide the CVE/package/version facts that are known.

### 15.9 AI stage behavior

- `AI_ANALYSIS` is optional and never blocks scan completion.
- Generate explanations for critical/high findings up to a configurable limit (default 10) during the scan; generate others on demand.
- If no LLM key is configured, use deterministic summaries and mark `mode=deterministic`.
- If the LLM fails, fall back and mark `status=fallback`; do not fail the scan.
- The UI clearly labels AI-generated interpretation and lists sources.

---

## 16. Artifact Storage

### 16.1 Interface

```go
type Store interface {
    Put(ctx context.Context, key string, r io.Reader, opts PutOptions) (Object, error)
    Get(ctx context.Context, key string) (io.ReadCloser, Object, error)
    Delete(ctx context.Context, key string) error
    Stat(ctx context.Context, key string) (Object, error)
    SignedURL(ctx context.Context, key string, ttl time.Duration) (string, error)
}
```

Implementations:

- `LocalStore`: filesystem under `SCX_ARTIFACT_LOCAL_DIR`, with `filepath.Clean` + prefix checks, atomic temp-file rename, and 0600 permissions.
- `S3Store`: AWS SDK v2, SSE-S3/SSE-KMS, presigned URLs, checksum verification.

### 16.2 Rules

- Keys are server-generated; never accept a client-supplied storage key.
- Validate content type and size limits.
- Store SHA-256; verify on read when practical.
- Local downloads stream through the API with authorization; S3 downloads use short-lived presigned URLs.
- Artifacts are scoped to a scan and authorized by the scan owner.
- Retention is configurable; deletion is soft/tombstoned for referenced artifacts.
- Never store raw secrets; redact before writing.

---

## 17. API Design

### 17.1 Conventions

- Base path: `/api/v1`.
- JSON only; `Content-Type: application/json`.
- Errors:

```json
{
  "error": {
    "code": "invalid_repository_url",
    "message": "Only public github.com HTTPS repository URLs are supported.",
    "details": {"field": "repository_url"},
    "request_id": "..."
  }
}
```

- Pagination: `?limit=50&cursor=...`; response `{"items": [...], "next_cursor": "..."}`.
- Idempotency: `Idempotency-Key` on `POST /scans`; replay returns the original resource.
- Versioning: path-based; breaking changes require `/api/v2`.
- OpenAPI 3.1 document is the contract; CI validates it and generates frontend types.
- Request IDs are returned in `X-Request-ID` and included in logs/traces.

### 17.2 Endpoints

| Method | Path | Auth | Purpose |
|---|---|---|---|
| `GET` | `/healthz` | None | Liveness |
| `GET` | `/readyz` | None | DB/Redis/storage readiness |
| `GET` | `/metrics` | Internal | Prometheus metrics |
| `POST` | `/api/v1/auth/register` | None (configurable) | Create account |
| `POST` | `/api/v1/auth/login` | None | Create session |
| `POST` | `/api/v1/auth/logout` | Session | Revoke session |
| `GET` | `/api/v1/me` | Session/token | Current user |
| `POST` | `/api/v1/tokens` | Session | Create API token |
| `GET` | `/api/v1/tokens` | Session | List token metadata |
| `DELETE` | `/api/v1/tokens/{id}` | Session | Revoke token |
| `POST` | `/api/v1/repositories/validate` | Session/token | Validate URL + fetch metadata |
| `POST` | `/api/v1/repositories` | Session/token | Register repository |
| `GET` | `/api/v1/repositories` | Session/token | List owned repositories |
| `GET` | `/api/v1/repositories/{id}` | Session/token | Repository detail |
| `DELETE` | `/api/v1/repositories/{id}` | Session/token | Delete repository (if no active scans) |
| `POST` | `/api/v1/scans` | Session/token | Create scan (async) |
| `GET` | `/api/v1/scans` | Session/token | List scans |
| `GET` | `/api/v1/scans/{id}` | Session/token | Scan status + stages |
| `POST` | `/api/v1/scans/{id}/cancel` | Session/token | Request cancellation |
| `GET` | `/api/v1/scans/{id}/events` | Session/token | SSE progress (optional; polling first) |
| `GET` | `/api/v1/scans/{id}/findings` | Session/token | Filterable findings |
| `GET` | `/api/v1/findings/{id}` | Session/token | Finding detail |
| `GET` | `/api/v1/scans/{id}/sbom` | Session/token | SBOM metadata |
| `GET` | `/api/v1/scans/{id}/sbom/components` | Session/token | Paginated components |
| `GET` | `/api/v1/scans/{id}/sbom/download` | Session/token | Download CycloneDX/SPDX |
| `GET` | `/api/v1/scans/{id}/image` | Session/token | Image metadata/findings |
| `GET` | `/api/v1/scans/{id}/signature` | Session/token | Signature status |
| `GET` | `/api/v1/scans/{id}/provenance` | Session/token | Provenance status |
| `GET` | `/api/v1/scans/{id}/policies` | Session/token | Policy evaluation + violations |
| `POST` | `/api/v1/findings/{id}/explain` | Session/token | Request AI/deterministic explanation |
| `GET` | `/api/v1/findings/{id}/explanation` | Session/token | Retrieve explanation |
| `GET` | `/api/v1/scans/{id}/report` | Session/token | Report metadata |
| `GET` | `/api/v1/scans/{id}/report/download` | Session/token | Download report |
| `GET` | `/api/v1/scans/{id}/compare` | Session/token | Compare with a previous scan (later) |

### 17.3 Progress delivery

Start with polling `GET /scans/{id}` every 2 seconds with exponential backoff. It is simple, cache-friendly, and robust. Add SSE only if polling is measurably insufficient; avoid WebSockets for this use case.

---

## 18. Authentication and Authorization

### 18.1 Browser sessions

- `POST /auth/login` verifies Argon2id password hash.
- Creates an opaque random token (32 bytes), stores only its SHA-256 hash in `sessions`.
- Sets `scx_session` cookie: `HttpOnly`, `Secure` in production, `SameSite=Lax`, `Path=/`.
- Session expiry: 7 days idle / 30 days absolute; rotate on privilege change.
- CSRF: double-submit token for state-changing requests, in addition to `SameSite=Lax`.
- Logout revokes the session row.

### 18.2 API tokens

- Format: `scx_pat_<random>`; store only a hash and a prefix for display.
- Scopes: `scans:read`, `scans:write`, `artifacts:read`, `explanations:write`.
- Expiry and revocation; `last_used_at` updated asynchronously.
- Bearer token auth for CI and GitHub Action.
- Tokens are shown once at creation; never retrievable afterward.

### 18.3 Authorization

- All repositories, scans, findings, artifacts, and explanations are owned by a user.
- Queries always include `owner_id`/`requested_by`; do not rely on UI filtering.
- Return `404` for resources the caller does not own (avoid existence leaks).
- Admin role is for local operations; no organization RBAC initially.
- Rate limits: per-IP login attempts, per-user scan creation, per-user explanation requests.

### 18.4 Why opaque sessions instead of JWT

Opaque sessions are revocable, require no signing-key rotation, and are simple to store. JWTs would add token validation complexity and make immediate revocation harder. For a developer product with a browser UI and API tokens, opaque sessions are the better default.

---

## 19. Frontend Architecture

### 19.1 Stack

- Next.js (App Router), TypeScript, Tailwind CSS, shadcn/ui, TanStack Query.
- Generated API types from OpenAPI (`openapi-typescript`) to prevent drift.
- Server components for initial authenticated data where appropriate; TanStack Query for polling and mutations.
- Next.js rewrites `/api/*` to the backend to keep cookies same-origin and avoid CORS.

### 19.2 Pages

| Route | Purpose |
|---|---|
| `/` | Overview: real counts, recent scans, posture, activity |
| `/scans/new` | Repository URL, validation, scan configuration, start |
| `/scans/[id]` | Progress, stages, duration, repository/commit metadata |
| `/scans/[id]/findings` | Filterable findings table + detail drawer |
| `/scans/[id]/sbom` | Components, versions, ecosystems, licenses, download |
| `/scans/[id]/container` | Image metadata, base image, vulnerabilities, signature/provenance |
| `/scans/[id]/policies` | Policy result, violations, remediation |
| `/scans/[id]/ai` | AI/deterministic explanations for the scan |
| `/findings/[id]` | Finding detail + AI explanation |
| `/history` | Scan history and comparison |

### 19.3 Design direction

- Developer-first: dense but readable tables, monospace identifiers, clear severity tokens, keyboard navigation.
- No generic SaaS hero cards or fake charts. Every metric comes from the API.
- Empty, loading, error, and partial states are first-class.
- Show "unknown" rather than guessing direct/transitive or base image.
- Distinguish facts from AI interpretation visually; always show sources.
- Responsive: tables collapse to cards on small screens; filters become a sheet.
- Accessibility: semantic HTML, focus states, contrast, reduced motion.

### 19.4 Data fetching

- Poll scan detail while `PENDING`/`RUNNING`; stop on terminal states.
- Optimistic cancel with rollback on error.
- Cache findings/components with cursor pagination.
- Surface request IDs in error toasts for support.

---

## 20. Security Boundaries and Threat Model

### 20.1 Boundaries

| Boundary | Trust | Controls |
|---|---|---|
| Internet → API | Untrusted | TLS, auth, rate limits, input validation, request size limits, CSRF |
| API → PostgreSQL | Trusted network | Least-privilege DB user, parameterized SQL, TLS in production |
| API → worker | Control only | Durable queue; API cannot execute arbitrary commands |
| Worker → repository | Untrusted | Sandbox, no host secrets, no code execution, egress allowlist, time/size limits |
| Worker → scanner tools | Trusted binaries | Pinned versions, checksummed images, no shell |
| Worker → artifact store | Scoped | Least-privilege credentials, server-generated keys, checksums |
| API → Kubernetes | Least privilege | Namespaced RBAC to create/delete Jobs only |
| LLM provider | Untrusted output | Public data only, strict schema, citation validation, fallback |

### 20.2 Threat table

| Threat | Impact | Mitigation |
|---|---|---|
| SSRF via repository URL | Access internal services | GitHub-only allowlist, HTTPS, no userinfo/ports/IPs, no arbitrary redirects |
| Command injection | Host compromise | No shell; validated args; fixed tool paths; sanitized env |
| Path traversal | Read/write outside workspace | Server-generated paths; `filepath.Clean` + prefix checks; no symlink following |
| Malicious Dockerfile | Host compromise | Rootless BuildKit, no host socket, no network by default, resource limits, feature flag |
| Huge/malicious repo | DoS | Size/file limits, clone timeout, stage timeout, disk quotas |
| Secret leakage in logs/artifacts | Credential exposure | Gitleaks redaction; never log env values; access-controlled artifacts |
| Compromised scanner action/image | Supply-chain compromise | Pin actions by SHA; pin tool versions/digests; verify checksums |
| Prompt injection via advisory text | Misleading explanation | Delimit untrusted text; instruct model; schema validation; citations; fallback |
| LLM hallucination | False security advice | Facts from structured retrieval; output validation; citations; deterministic fallback |
| Artifact tampering | False report | SHA-256 checksums; scoped storage; optional object lock |
| Cross-tenant access | Data leak | Ownership checks in every query; 404 on non-owned resources |
| Kubernetes escape | Cluster compromise | Restricted PSS, non-root, no privileged, no hostPath, NetworkPolicy, quotas |
| AWS cost runaway | Budget exhaustion | No auto-apply; budget alarms; cost-gated modules; teardown runbook |

### 20.3 Secret handling

- Gitleaks findings store rule, path, line, fingerprint, and redacted preview only.
- Scanner logs are redacted before storage.
- Environment values are never rendered into image metadata; only keys.
- API tokens and session tokens are stored hashed.
- AWS credentials come from IRSA/OIDC, never from repository or scan input.
- LLM requests exclude secrets and repository contents.

---

## 21. Observability

### 21.1 Logs

- `slog` JSON to stdout.
- Fields: `service`, `version`, `env`, `request_id`, `user_id`, `scan_id`, `stage`, `tool`, `duration_ms`, `error_code`.
- Redact tokens, cookies, authorization headers, secret values, and environment values.
- Scan events are persisted for the UI; full logs are artifacts.

### 21.2 Traces

- OpenTelemetry HTTP middleware, database spans, Redis spans, stage spans, tool spans.
- Propagate trace context to worker jobs via stored trace IDs.
- OTLP exporter optional; no hard dependency in local development.

### 21.3 Metrics

- HTTP: request rate, errors, latency (RED).
- Scans: created/completed/failed/cancelled, stage duration histogram, queue age.
- Workers: heartbeats, active jobs, tool failures.
- Storage: artifact bytes, write/read errors.
- AI: requests, latency, token usage, fallback rate.
- Policy: evaluations, violations by policy ID.

### 21.4 Health

- API `/healthz`: process alive.
- API `/readyz`: PostgreSQL, Redis, artifact store.
- Worker `/healthz`: process alive.
- Worker `/readyz`: DB, tools, store, heartbeat.
- Alert on queue age, failed scan rate, no healthy workers, storage errors.

---

## 22. Configuration

All configuration is environment-based; no global mutable config. Validate at startup and fail closed in production.

| Variable | Purpose | Default |
|---|---|---|
| `SCX_ENV` | `development`/`test`/`production` | `development` |
| `SCX_HTTP_ADDR` | API listen address | `:8080` |
| `SCX_DATABASE_URL` | PostgreSQL DSN | required |
| `SCX_REDIS_URL` | Redis URL | required |
| `SCX_SESSION_SECRET` | Session/CSRF secret | required in production |
| `SCX_ARTIFACT_BACKEND` | `local`/`s3` | `local` |
| `SCX_ARTIFACT_LOCAL_DIR` | Local artifact root | `./var/artifacts` |
| `SCX_S3_BUCKET` | S3 bucket | required for S3 |
| `SCX_S3_REGION` | S3 region | — |
| `SCX_S3_ENDPOINT` | S3-compatible endpoint | — |
| `SCX_WORKSPACE_DIR` | Worker workspace root | `./var/workspaces` |
| `SCX_WORKER_CONCURRENCY` | Concurrent stages | `2` |
| `SCX_MAX_REPO_BYTES` | Clone size limit | `262144000` |
| `SCX_CLONE_TIMEOUT` | Clone timeout | `120s` |
| `SCX_STAGE_TIMEOUT` | Default stage timeout | `10m` |
| `SCX_ENABLE_IMAGE_BUILD` | Enable rootless builds | `false` |
| `SCX_BUILDKIT_ADDR` | Rootless BuildKit socket | — |
| `SCX_COSIGN_IDENTITY_REGEXP` | Keyless identity policy | — |
| `SCX_COSIGN_OIDC_ISSUER` | Keyless issuer policy | — |
| `SCX_OPA_POLICY_DIR` | Policy override directory | embedded |
| `SCX_AI_ENABLED` | Enable AI stage | `true` |
| `SCX_LLM_BASE_URL` | OpenAI-compatible endpoint | — |
| `SCX_LLM_API_KEY` | LLM key | — |
| `SCX_LLM_MODEL` | Model name | — |
| `SCX_LLM_TIMEOUT` | LLM timeout | `30s` |
| `SCX_GITHUB_TOKEN` | GitHub API metadata token | optional |
| `SCX_LOG_LEVEL` | Log level | `info` |
| `SCX_OTEL_EXPORTER_OTLP_ENDPOINT` | OTLP endpoint | optional |

Production validation rejects development defaults, missing secrets, and invalid URLs.

---

## 23. Deployment and AWS Cost Constraints

### 23.1 Local (default)

- `docker compose up` starts PostgreSQL, Redis, migrations, API, worker, and optionally the frontend.
- Artifacts and workspaces are local volumes.
- Image builds are disabled unless rootless BuildKit is explicitly enabled.
- No AWS account is required.

### 23.2 Kubernetes (Phase 9)

- Local `kind` cluster for integration tests.
- API Deployment + one Job per scan.
- Restricted security contexts, NetworkPolicy, quotas, TTL cleanup.
- S3-compatible storage or a local PVC for development; S3 in production.
- BuildKit design spike; do not ship privileged builds.

### 23.3 AWS (Phase 10, optional)

Target components: EKS, ECR, S3, RDS PostgreSQL, ElastiCache Redis, IAM/IRSA, VPC, CloudWatch.

**Budget reality:** approximately **$99** remains. The full target stack is not affordable for a month. Approximate on-demand costs (verify with the AWS Pricing Calculator; prices change):

| Component | Approx. monthly cost |
|---|---|
| EKS control plane | ~$73 |
| NAT Gateway | ~$33 + data |
| One `t3.medium` node | ~$30 |
| RDS `db.t4g.micro` + storage | ~$14 |
| ElastiCache `cache.t4g.micro` | ~$12 |
| ALB | ~$16 + LCU |
| S3 + ECR (small) | ~$1-3 |
| **Total** | **~$180+/month** |

Even a minimal EKS + node + NAT is ~$136/month. A short demo (48 hours) might cost ~$10-15, but teardown failures can leave billable resources running.

**Recommendation:**

- Keep AWS deferred. Use local Docker Compose for all development.
- If cloud validation is needed, start with **S3 + ECR only** (pennies), behind feature flags.
- Do not create EKS, RDS, NAT Gateways, load balancers, or ElastiCache without written approval and a cost estimate.
- Add AWS Budgets alarms and a teardown checklist before any apply.
- Never run `terraform apply` or `terraform destroy` automatically; require explicit approval.
- Provide `terraform plan` in CI with read-only credentials; no auto-apply.

---

## 24. Key Decisions and Trade-offs

### D1. Rewrite the backend in Go rather than extend Flask

- **Options:** extend Flask; strangler with Go; full rewrite.
- **Recommendation:** add Go in parallel, retire Flask after Phase 1.
- **Why:** the Flask app has no product domain; 252 LOC is cheaper to replace than to evolve. A strangler adds routing/proxy complexity for no preserved behavior.
- **Trade-off:** temporary duplication of health endpoints and Compose services. Mitigate by keeping Flask out of the new product path and retiring it quickly.

### D2. `chi` vs Gin

- **Recommendation:** `chi`.
- **Why:** standard `net/http`, simple middleware, easy tests, no custom context.
- **Trade-off:** less built-in binding/validation than Gin; use stdlib decoding and targeted validation.

### D3. `pgx` + `sqlc` vs ORM

- **Recommendation:** `pgx` + `sqlc`.
- **Why:** explicit SQL, type safety, predictable performance, easier security review.
- **Trade-off:** more SQL to write; migrations and queries must be maintained.

### D4. PostgreSQL queue vs Redis queue

- **Recommendation:** PostgreSQL durable queue; Redis for coordination.
- **Why:** one source of truth; transactional scan/stage state; no dual-write recovery.
- **Trade-off:** lower throughput; acceptable for the target scale. Revisit with measurements.

### D5. OPA Go SDK vs OPA CLI

- **Recommendation:** SDK.
- **Why:** no subprocess, typed errors, easy unit tests, no shell.
- **Trade-off:** larger binary/dependency; embedded policy updates require a rebuild (override directory for local).

### D6. Opaque sessions vs JWT

- **Recommendation:** opaque sessions + API tokens.
- **Why:** revocable, simple, no signing-key rotation, browser- and CI-friendly.
- **Trade-off:** database lookup per request; cacheable and fine at this scale.

### D7. Structured retrieval vs embeddings first

- **Recommendation:** structured OSV/NVD/GHSA retrieval; no vector DB initially.
- **Why:** grounded, cheap, measurable; most vulnerability questions are keyed by CVE/package/version.
- **Trade-off:** weaker semantic search for unstructured docs; add pgvector only if needed.

### D8. Rootless BuildKit vs Docker socket

- **Recommendation:** rootless BuildKit; image builds disabled by default.
- **Why:** no host Docker socket, no privileged daemon, isolated untrusted Dockerfiles.
- **Trade-off:** more setup; user namespaces required; build compatibility issues. Keep image scanning optional.

### D9. Local worker vs Kubernetes Jobs first

- **Recommendation:** local worker first; Kubernetes Jobs in Phase 9.
- **Why:** validate orchestration and scanner adapters before adding cluster complexity.
- **Trade-off:** local isolation is weaker; mitigate with containers and no API execution.

### D10. S3 vs local filesystem

- **Recommendation:** `ArtifactStore` interface; local first, S3 interchangeable.
- **Why:** fast local development; production-ready object storage without rewriting services.
- **Trade-off:** two implementations to test; contract tests are required.

### D11. Cosign CLI vs Go library

- **Recommendation:** CLI adapter first; consider the library if parsing/exit-code classification becomes fragile.
- **Why:** faster integration, matches documented Cosign behavior, easy fixtures.
- **Trade-off:** version drift; pin the Cosign image/version and test output parsing.

### D12. Next.js frontend

- **Recommendation:** Next.js App Router + TypeScript + Tailwind + shadcn/ui + TanStack Query.
- **Why:** no existing frontend; strong ecosystem; server-side auth/cookie handling; requested stack.
- **Trade-off:** Node runtime in deployment; keep the API as the source of truth and avoid duplicating business logic.

---

## 25. Known Limitations and Deferred Work

- Private repositories and GitHub App installation.
- Organization/team RBAC, SSO, billing.
- Full multi-tenant isolation beyond per-user ownership.
- Kubernetes image builds with rootless BuildKit (design spike).
- Vector search/embeddings for advisory retrieval.
- Vulnerability trend analytics and cross-scan diffing beyond a basic comparison.
- License compliance and legal policy packs.
- Malware/dynamic analysis.
- Runtime security (Falco) integration.
- Notifications (email/Slack).
- SLSA provenance generation for scanned repositories.
- AWS production deployment and HA.
- Performance optimization for very large monorepos.

These are explicitly deferred; they must not be described as implemented in product documentation.

---

## 26. Architecture Acceptance Criteria

Before Phase 1 implementation begins, confirm:

1. Modular monolith with separate `api` and `worker` binaries is the right shape.
2. PostgreSQL is the durable queue and source of truth; Redis is coordination/cache.
3. Artifact storage is an interface with local-first and S3 implementations.
4. Scanner adapters are capability-specific and preserve raw artifacts.
5. Policy is Rego/OPA, not Go conditionals.
6. AI is optional, grounded, and citation-validated.
7. Kubernetes execution is deferred until local orchestration is reliable.
8. AWS is deferred and cost-gated; no billable resources without approval.

If these are accepted, proceed to Phase 1 as scoped in `docs/IMPLEMENTATION_ROADMAP.md`.
