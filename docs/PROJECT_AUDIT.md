# Project Audit — Secure Software Delivery Platform → SupplyChainX

| Field | Value |
|---|---|
| Status | Phase 0 deliverable — awaiting approval |
| Date | 2026-12-05 |
| Audited commit | `20fb240` (`feat(terraform): add VPC module for EKS networking foundation`) |
| Working tree at audit start | Clean |
| Audit method | Full file inventory, source review, git history review, isolated test execution, endpoint probing, tool availability check |
| Application code modified | None. This document and two companion documents are the only additions. |

---

## 1. Executive Summary

The repository is **not** the DevSecOps platform described in its README. It is a small Flask CRUD demo (252 lines of Python, 58 tracked files, 36 of which are empty) plus a GitHub Actions workflow that performs several real security steps. The only substantive implementation is:

- A Flask application factory with three blueprints: health, metrics, and unauthenticated user CRUD.
- SQLAlchemy models for a single `users` table.
- A Dockerfile and Docker Compose topology for Flask + PostgreSQL + Redis.
- A CI workflow that runs two tests, a non-blocking Semgrep scan, Trivy filesystem/image scans, a Trivy-generated CycloneDX SBOM, an ECR push via GitHub OIDC, and keyless Cosign signing.

Everything else claimed by the README — Syft, Gitleaks, Cosign verification, OPA, Kyverno, Falco, Argo CD, Helm, Kubernetes manifests, Terraform infrastructure, observability, GitOps workflows, runbooks, ADRs, and scripts — is either absent, an empty placeholder, or only a CI step rather than a product capability.

Two defects were confirmed at runtime: `/metrics` raises `NameError` because `CONTENT` is undefined, and `src/database/redis.py` cannot be imported because it references `Config.REDIS_URL` (defined only on subclasses) and uses the misspelled `decode_response` argument. The production container also runs `DevelopmentConfig` because `wsgi.py` calls `create_app()` without selecting a config.

The existing application is **not a viable base for the SupplyChainX backend**. Its domain logic is trivial, has no authentication, no scan model, no migrations, no job orchestration, and no artifact storage. A controlled Go rewrite is simpler and safer than strangling a 252-line demo. The reusable assets are the Docker/Compose topology, the CI security patterns (OIDC → ECR, Trivy, Cosign), the `.gitignore`/`.semgrepignore` conventions, and the non-root container posture. Those should be preserved and improved, not discarded.

**Recommendation:** Approve a Go modular-monolith backend built alongside the Flask app, with the Flask app retired only after the Go API passes its Phase 1 acceptance criteria. Do not attempt to reuse the Flask CRUD code.

---

## 2. Repository Snapshot

| Metric | Value |
|---|---|
| Tracked files | 58 |
| Empty tracked files | 36 (62%) |
| Python source lines | 252 |
| YAML lines (CI, Compose, empty K8s) | 185 |
| Go files | 0 |
| Terraform files | 5 (all 0 bytes) |
| Frontend | None |
| Database migrations | None |
| Security policy files (Rego) | None |
| Scanner adapters | None |
| Product tests | 2 |

### 2.1 Non-empty implementation files

```text
README.md                                  9.5 KB   (aspirational, inaccurate)
.github/workflows/ci.yml                   3.6 KB   (real CI)
app/Dockerfile                             385 B
app/docker-compose.yaml                    765 B
app/requirements.txt                       103 B
app/src/app.py                             1.4 KB
app/src/config.py                          709 B
app/src/wsgi.py                            50 B
app/src/api/health.py                      200 B
app/src/api/metrics.py                     291 B   (broken)
app/src/api/users.py                       1.4 KB
app/src/database/db.py                     58 B
app/src/database/redis.py                  125 B   (broken)
app/src/models/__init__.py                 659 B
app/tests/test_health.py                   234 B
app/tests/test_users.py                    226 B   (tests `/`, not users)
requirements.txt                           408 B   (duplicate, unused by CI)
```

### 2.2 Empty placeholders

All of the following are 0 bytes. Most were added empty in commit `59eb18f`; the VPC module files were added empty in commit `20fb240`. None were ever populated.

```text
.env.example
LICENSE
Makefile
app/Makefile
app/src/__init__.py
app/src/api/__init__.py
app/src/utils/logger.py
docs/architecture/architecture.md
docs/architecture/aws.md
docs/architecture/kubernetes.md
docs/architecture/pipeline.md
docs/decisions/adr-001-repository-structure.md
docs/decisions/adr-002-gitops.md
docs/decisions/adr-003-security.md
docs/runbooks/deployment.md
docs/runbooks/incident-response.md
docs/runbooks/rollback.md
infrastructure/helm/secure-app/Chart.yaml
infrastructure/helm/secure-app/values.yaml
infrastructure/kubernetes/base/configmap.yaml
infrastructure/kubernetes/base/deployment.yaml
infrastructure/kubernetes/base/kustomization.yaml
infrastructure/kubernetes/base/namespace.yaml
infrastructure/kubernetes/base/secret.yaml
infrastructure/kubernetes/base/service.yaml
infrastructure/kubernetes/base/serviceaccount.yaml
infrastructure/terraform/modules/vpc/README.md
infrastructure/terraform/modules/vpc/locals.tf
infrastructure/terraform/modules/vpc/main.tf
infrastructure/terraform/modules/vpc/outputs.tf
infrastructure/terraform/modules/vpc/variables.tf
infrastructure/terraform/modules/vpc/versions.tf
scripts/bootstrap.sh
scripts/cleanup.sh
scripts/install-tools.sh
scripts/verify.sh
```

### 2.3 Missing directories

`backend/`, `frontend/`, `security/`, `integrations/`, `tests/` (repository-level), and `argocd/` do not exist. There is no `security/policies/` directory, no scanner configuration directory, and no GitHub Action.

---

## 3. Verification Performed

I did not rely on the README. I read every non-empty file, inspected git history, created a disposable virtual environment outside the repository, ran the test suite, imported every module, and exercised the HTTP endpoints.

### 3.1 Test execution

```text
$ python -m pytest -q
..                                                                       [100%]
2 passed in 0.22s
```

Both tests only assert `status_code == 200` for `/health` and `/`. `test_users.py` does not test the users API at all. There are no database, auth, error-path, scanner, or orchestration tests.

### 3.2 Endpoint probing

| Request | Result |
|---|---|
| `GET /` | `200` — returns application name/version |
| `GET /health` | `200` — `{"status":"healthy"}` |
| `GET /metrics` | **`NameError: name 'CONTENT' is not defined`** |
| `GET /users` | `200` — returns all users, no authentication |
| `POST /users` with valid JSON | `201` — creates user |
| `POST /users` with invalid email | `201` — accepts `not-an-email` |
| `POST /users` with duplicate email | **`500`** — unhandled `IntegrityError`, HTML error page |
| `POST /users` without JSON content type | `415` — HTML error page, not the API's JSON error shape |
| `GET /users/999` | `404` — HTML error page |
| `import src.database.redis` | **`AttributeError: type object 'Config' has no attribute 'REDIS_URL'`** |

### 3.3 Environment limitations

These limitations mean some claims could not be verified end-to-end:

| Capability | Status during audit |
|---|---|
| Docker daemon | Not running (`/home/aerion/.docker/desktop/docker.sock` missing) |
| Live PostgreSQL | Not running (`pg_isready`: no response) |
| Redis server | Not installed |
| Trivy, Syft, Cosign, OPA, Semgrep, Gitleaks, Helm | Not installed |
| Go | `go1.27.4` available |
| Node.js | `v24.19.0` available |
| Terraform | Available |
| kubectl, kind | Available |

The Dockerfile, Compose stack, CI workflow, and infrastructure were reviewed statically. They were **not** executed. No claim in this audit should be read as "the Docker build works" or "the CI workflow passes."

---

## 4. As-Built Architecture

```text
Developer / HTTP client
        │
        ▼
Flask app (Gunicorn, port 5000)
  ├── GET /                 inline route
  ├── GET /health           health blueprint (shallow)
  ├── GET /metrics          metrics blueprint (broken)
  └── /users CRUD           users blueprint (no auth, no validation)
        │
        ├── SQLAlchemy ──► PostgreSQL (dev/prod) or SQLite (tests)
        │                  schema created by db.create_all()
        │                  no migrations
        │
        └── redis.py       broken, unused

Docker Compose: postgres + redis + app
CI (GitHub Actions): pytest → Semgrep (non-blocking) → OIDC → ECR
                     → Docker build → Trivy fs/image → Trivy SBOM
                     → push → Cosign sign
```

There is no scan domain, no worker, no queue consumer, no artifact store, no scanner adapter, no policy engine, and no AI layer. The CI workflow is a build pipeline for the Flask demo, not a product scanning engine.

---

## 5. Component-by-Component Audit

Status definitions:

- **Implemented** — code exists and was verified to work in this audit.
- **Partial** — code exists but is incomplete, unverified, or covers only part of the claimed capability.
- **Broken** — code exists but fails at runtime.
- **Documented only** — README claims it; no implementation exists.
- **Placeholder** — tracked file/directory exists but is empty.
- **Missing** — no file or directory exists.

### 5.1 Application runtime

| Component | Status | Evidence | Assessment |
|---|---|---|---|
| Flask application factory | Implemented | `app/src/app.py:21-45` | Works. Registers three blueprints and calls `db.create_all()` on startup. |
| Environment config classes | Partial | `app/src/config.py` | Development/Testing/Production classes exist, but `wsgi.py` always uses the default `DevelopmentConfig`. |
| Production config selection | Broken | `app/src/wsgi.py:3` | Gunicorn runs `create_app()` with `DevelopmentConfig`, even in the production image. `FLASK_ENV` is only read in the `__main__` block. |
| Graceful shutdown | Missing | — | No signal handling; relies on Gunicorn defaults. |
| Structured logging | Missing | `app/src/utils/logger.py` is 0 bytes | No request IDs, no JSON logs, no log redaction. |
| Error handling | Partial | `app/src/api/users.py` | Ad-hoc JSON errors; unhandled `IntegrityError` returns 500 HTML; 404/415 return HTML. |
| Health check | Partial | `app/src/api/health.py` | Liveness only; does not check database, Redis, storage, or worker health. |
| Metrics | Broken | `app/src/api/metrics.py:10` | `mimetype=CONTENT` references an undefined name. `CONTENT_TYPE_LATEST` is imported but unused. |
| Redis integration | Broken and unused | `app/src/database/redis.py:6-7` | `Config.REDIS_URL` does not exist on the base class; `decode_response` is the wrong argument name. No module imports this file. |
| Authentication | Missing | — | No login, sessions, tokens, password hashing, or middleware. |
| Authorization | Missing | — | `/users` exposes all users and allows deletion without any check. |
| Input validation | Partial | `app/src/api/users.py:41-49` | Only presence checks. Invalid email accepted; no length/format validation; no pagination. |
| CORS / CSRF / rate limiting | Missing | — | Not applicable yet because there is no auth, but required before a browser UI. |
| Security headers | Missing | — | No CSP, HSTS, X-Content-Type-Options, etc. |
| Request size limits | Missing | — | No `MAX_CONTENT_LENGTH`. |

### 5.2 API surface

| Endpoint | Status | Notes |
|---|---|---|
| `GET /` | Implemented | Returns product name/version. |
| `GET /health` | Implemented | Shallow. |
| `GET /metrics` | Broken | 500 on every request. |
| `GET /users` | Implemented | Unauthenticated list of emails. |
| `GET /users/<id>` | Implemented | Unauthenticated; HTML 404 for missing. |
| `POST /users` | Partial | No email validation; duplicate email → 500; no idempotency; no auth. |
| `DELETE /users/<id>` | Implemented | Unauthenticated destructive operation. |

### 5.3 Data layer

| Component | Status | Evidence | Assessment |
|---|---|---|---|
| SQLAlchemy integration | Implemented | `app/src/database/db.py` | `db = SQLAlchemy()`. |
| PostgreSQL configuration | Partial | `app/src/config.py:13-21` | URL configured; no live PostgreSQL was available to verify. |
| Schema management | Broken design | `app/src/app.py:42-43` | `db.create_all()` on every startup. No migrations, no versioning, no rollback, race-prone with multiple workers. |
| User model | Implemented | `app/src/models/__init__.py` | `id`, `username`, `email` (unique), `created_at`. No password, no status, no roles. |
| Scan/domain models | Missing | — | No repositories, scans, stages, findings, SBOMs, images, policies, explanations, or reports. |
| Redis usage | Missing | — | Broken module is never used. No caching, queue, locks, or pub/sub. |
| Transactions | Partial | `app/src/api/users.py:56-57` | Single commit per request; no explicit rollback/error handling. |
| Connection pooling | Default | — | No tuning, timeouts, or health checks. |

### 5.4 Container and local development

| Component | Status | Evidence | Assessment |
|---|---|---|---|
| Dockerfile | Implemented (static review) | `app/Dockerfile` | Python 3.12 slim, non-root `appuser`, Gunicorn. Base image not digest-pinned; no healthcheck; single-stage; pip install as root. |
| Docker Compose | Implemented (static review) | `app/docker-compose.yaml` | PostgreSQL 17, Redis 8, Flask app. No healthchecks, no resource limits, no worker, no migration job, Redis unauthenticated, hardcoded dev password. |
| `.dockerignore` | Implemented | `app/.dockerignore` | Excludes `.git`, tests, caches, `.env`. |
| Root `.env.example` | Placeholder | 0 bytes | No documented configuration. |
| `app/.env.example` | Partial | 9 lines | Database name `tasks` does not match Compose's `platform`; `DEBUG` is unused by the config classes. |
| Makefile | Placeholder | Root and `app/Makefile` are 0 bytes | No developer entry points. |
| Scripts | Placeholder | All four `scripts/*.sh` are 0 bytes | No bootstrap, cleanup, install, or verify automation. |

### 5.5 CI/CD and supply chain

The workflow at `.github/workflows/ci.yml` is the most substantive engineering asset in the repository.

| Step | Status | Evidence | Assessment |
|---|---|---|---|
| Checkout / Python setup | Implemented | Lines 29-37 | Standard actions, tag-pinned (`@v4`, `@v5`). |
| Install dependencies | Implemented | Lines 39-43 | Installs unpinned `app/requirements.txt`, not the pinned root `requirements.txt`. |
| Tests | Implemented | Lines 45-47 | Runs the two trivial tests. |
| Semgrep SAST | Partial | Lines 49-58 | `--config=auto` and `|| true`; findings never fail the build. `.semgrepignore` excludes `.github/`, so workflow misconfigurations are not scanned. |
| AWS OIDC → ECR | Implemented (not executed) | Lines 60-70 | Hardcoded account `884538755968` and role name. No environment protection or approval. Runs on `pull_request` as well as `push`. Trust policy is not in the repository, so it cannot be audited. |
| Docker build | Implemented (not executed) | Lines 72-84 | Buildx, local load, `latest` tag. |
| Trivy filesystem scan | Implemented (not executed) | Lines 86-95 | `CRITICAL,HIGH`, `ignore-unfixed`, exit code 1. No SARIF upload. |
| Trivy image scan | Implemented (not executed) | Lines 97-105 | Same severity policy. |
| SBOM generation | Partial | Lines 107-113 | Uses Trivy, not Syft. README claims Syft. No SPDX output, no signing, no attestation. |
| SBOM upload | Implemented | Lines 115-120 | GitHub Actions artifact only; not stored in product object storage. |
| ECR push | Implemented (not executed) | Lines 122-132 | Tagged by commit SHA; repository must already exist; no IaC creates it. |
| Cosign install/sign | Partial | Lines 134-144 | Keyless signing after push. No `cosign verify`, no attestation, no policy check. `COSIGN_EXPERIMENTAL` is legacy. |
| Action pinning | Weak | Lines 88, 99, 136 | `aquasecurity/trivy-action@master` and `sigstore/cosign-installer@v3` are mutable refs. Supply-chain risk. |
| Gitleaks | Missing | — | README claims it; no config or CI step. |
| Syft | Missing | — | README claims it; CI uses Trivy SBOM. |
| Cosign verification | Missing | — | Only signing. |
| OPA / Conftest | Missing | — | No policy checks. |
| Dependency review / Dependabot | Missing | — | README claims Dependabot; no config. |
| GitOps / Argo CD | Missing | — | Workflow `gitops.yml` was added empty and later deleted. |
| Release / security workflows | Missing | — | Added empty in `59eb18f`, deleted in `bae613c`. |

### 5.6 Infrastructure

| Component | Status | Evidence | Assessment |
|---|---|---|---|
| Terraform VPC module | Placeholder | 5 `.tf` files, all 0 bytes | No provider, variables, resources, or outputs. Cannot be planned or applied. |
| Other Terraform (EKS, ECR, S3, RDS, IAM) | Missing | — | No root module, backend, or environment configuration. |
| Kubernetes manifests | Placeholder | 7 YAML files, all 0 bytes | No deployment, service, config, secret, RBAC, or namespace content. |
| Helm chart | Placeholder | `Chart.yaml`, `values.yaml` are 0 bytes | Not a valid chart. |
| Argo CD | Missing | — | No directory, application, or project. |
| Kyverno | Missing | — | No policies. |
| Falco | Missing | — | No rules or deployment. |
| Network policies | Missing | — | No manifests. |
| Observability stack | Missing | — | No Prometheus, Grafana, Loki, OTel collector, or dashboards. |

### 5.7 Security tooling and configurations

| Tool | Status | Evidence | Assessment |
|---|---|---|---|
| Semgrep | Partial | CI only; `.semgrepignore` | No committed rule configuration; non-blocking; no product integration. |
| Gitleaks | Missing | — | No config, no CI, no adapter. |
| Trivy | Partial | CI only | No committed `trivy.yaml`, no adapter, no JSON parsing, no persistence. |
| Syft | Missing | — | Not used anywhere. |
| Cosign | Partial | CI signing only | No verification, attestation, identity policy, or product integration. |
| OPA | Missing | — | No Rego, no evaluation. |
| Kyverno | Missing | — | No cluster policies. |
| Falco | Missing | — | No runtime detection. |
| SBOM standards | Missing | — | No CycloneDX/SPDX persistence or explorer. |
| Artifact storage | Missing | — | No local or S3 abstraction. |
| Secret scanning | Missing | — | No Gitleaks/Trivy secret handling or redaction. |

### 5.8 Documentation and repository hygiene

| Component | Status | Assessment |
|---|---|---|
| `README.md` | Inaccurate | Describes a platform that does not exist. Useful only as a statement of intent. |
| `docs/architecture/*` | Placeholder | All 0 bytes. |
| `docs/decisions/*` | Placeholder | All 0 bytes. |
| `docs/runbooks/*` | Placeholder | All 0 bytes. |
| `LICENSE` | Placeholder | 0 bytes, while README says MIT. |
| `.gitignore` | Implemented | Reasonable Python ignores; needs Go/Node/Terraform/artifact additions. |
| `.semgrepignore` | Implemented | Excludes `.github/`, which is undesirable for workflow scanning. |
| Root `requirements.txt` | Partial | Pinned duplicate of `app/requirements.txt`; CI ignores it. Drift risk. |
| Git history | Mixed | Contains committed `__pycache__` in an earlier commit, later removed. No credentials identified in the reviewed files; no automated secret scan was run. |

---

## 6. README vs Reality

| README claim | Actual status | Evidence |
|---|---|---|
| Flask + PostgreSQL + Redis application | Partial | Flask works; PostgreSQL configured but unverified; Redis module broken and unused. |
| Unit/integration tests | Partial | Two smoke tests; no integration tests. |
| Semgrep SAST | Partial | CI runs it non-blocking; no rules committed. |
| Gitleaks secret detection | Missing | No implementation. |
| Trivy dependency/container scanning | Partial | CI-only, blocking at CRITICAL/HIGH; no product integration. |
| Syft SBOM generation | Missing | CI uses Trivy for SBOM. |
| Cosign image signing | Partial | CI signs; no verification or attestation. |
| Kyverno admission policies | Missing | No manifests. |
| Falco runtime security | Missing | No rules or deployment. |
| Argo CD GitOps | Missing | No Argo CD configuration. |
| Terraform AWS infrastructure | Placeholder | Empty VPC module; no root module. |
| Kubernetes manifests and Helm | Placeholder | All files empty. |
| Network policies and RBAC | Missing | No manifests. |
| Prometheus/Grafana/Loki/OpenTelemetry | Missing | No configuration. |
| AWS ECR push via OIDC | Implemented in CI (not executed) | `.github/workflows/ci.yml:60-132`; hardcoded account/role. |
| GitOps deployment workflow | Missing | Workflow was empty and deleted. |
| MIT license | Placeholder | `LICENSE` is 0 bytes. |
| Production-inspired, complete lifecycle | Inaccurate | Only a demo app and a CI pipeline exist. |

---

## 7. Defects and Risks

Severity reflects the risk **if the current code were deployed or extended as-is**. None of these are product capabilities yet.

### 7.1 Confirmed runtime defects

| ID | Severity | Defect | Evidence | Impact |
|---|---|---|---|---|
| D1 | High | `/metrics` raises `NameError` | `app/src/api/metrics.py:10` | Monitoring endpoint is always 500. |
| D2 | High | Redis module cannot be imported | `app/src/database/redis.py:6-7` | Any future use of Redis fails at import; current app silently has no Redis. |
| D3 | High | Production container uses `DevelopmentConfig` | `app/src/wsgi.py:3`, `app/src/app.py:21` | Production may use the development database URL and dev secret instead of production configuration. |
| D4 | High | Duplicate email returns 500 | `app/src/api/users.py:56-57` | Unhandled `IntegrityError`; HTML 500 instead of a stable API error. |
| D5 | Medium | Invalid email accepted | `app/src/api/users.py:41-49` | Data quality and potential abuse. |
| D6 | Medium | Non-JSON/missing-user requests return HTML | Flask defaults | API clients cannot rely on a consistent JSON error contract. |

### 7.2 Security and architecture risks

| ID | Severity | Risk | Evidence | Impact |
|---|---|---|---|---|
| S1 | Critical (before deployment) | No authentication or authorization on user data | `app/src/api/users.py` | Anyone can list, create, and delete users, including emails. |
| S2 | High | Weak default `SECRET_KEY` and no production validation | `app/src/config.py:9` | Session/CSRF compromise if a secret is not explicitly set. |
| S3 | High | No migrations; `create_all()` at startup | `app/src/app.py:42-43` | Schema drift, race conditions, no rollback path. |
| S4 | High | CI actions use mutable refs | `ci.yml:88,99,136` | A compromised upstream tag could execute in the pipeline. |
| S5 | High | No signature verification or attestation | CI signs only | Signing without verification does not establish trust. |
| S6 | High | Empty infrastructure creates false assurance | Empty Terraform/K8s/Helm | A reviewer may believe controls exist when they do not. |
| S7 | Medium | Semgrep is non-blocking and excludes `.github` | `ci.yml:58`, `.semgrepignore` | Security findings do not gate merges. |
| S8 | Medium | Unpinned Python dependencies in CI | `app/requirements.txt` | Non-reproducible builds; supply-chain drift. Root pinned file is unused. |
| S9 | Medium | Hardcoded AWS account/role and ECR assumptions | `ci.yml:64,126` | No environment separation; workflow fails if ECR repo/role absent. |
| S10 | Medium | OIDC credentials configured on pull requests | `ci.yml:3-9,60-65` | Depends on an unaudited role trust policy; least-privilege cannot be verified. |
| S11 | Medium | Docker base image not digest-pinned; no healthcheck | `app/Dockerfile:1` | Base image drift; orchestrators cannot probe readiness. |
| S12 | Medium | Compose has no healthchecks, limits, or Redis auth | `app/docker-compose.yaml` | Startup races and weak local isolation. |
| S13 | Low | `.semgrepignore` excludes `.github/` | `.semgrepignore` | Workflow misconfigurations are invisible to Semgrep. |
| S14 | Low | License file empty | `LICENSE` | Legal ambiguity despite README's MIT claim. |

### 7.3 Capability gaps relative to SupplyChainX

These are not defects in the current demo; they are the product that must be built.

- Repository URL validation, SSRF prevention, secure cloning, isolated workspaces.
- Ecosystem detection and dependency discovery.
- Syft SBOM generation, CycloneDX/SPDX persistence, and download.
- Trivy normalization, finding deduplication, severity policy, and filtering.
- Container image build isolation, image SBOM, and image configuration analysis.
- Cosign signature and provenance verification with explicit trust states.
- OPA policy evaluation with explainable violations.
- RAG retrieval, grounded AI explanations, deterministic fallback, and citations.
- Durable asynchronous scan orchestration, retries, cancellation, recovery, and worker health.
- Artifact storage abstraction (local and S3).
- Authentication, API tokens, ownership, and rate limiting.
- Frontend product interface.
- Kubernetes Jobs execution.
- AWS deployment with cost guardrails.
- GitHub Action and pull-request feedback.

---

## 8. Reuse Assessment

### 8.1 Reuse directly

| Asset | Reason |
|---|---|
| `.gitignore` conventions | Sound starting point; extend for Go, Node, Terraform, artifacts, workspaces. |
| `.semgrepignore` intent | Reuse, but stop excluding `.github/`. |
| Docker non-root pattern | Keep the principle in the Go multi-stage image. |
| Compose service topology | PostgreSQL + Redis + application is the right local shape; add API, worker, migrations, healthchecks. |
| CI OIDC → ECR pattern | Correct approach for keyless AWS auth; parameterize account/role and restrict to trusted branches. |
| CI Trivy/Semgrep/Cosign steps | Port the security intent into product adapters and a hardened release workflow. |
| Git history | Preserve as the historical record; no need to keep dead code to preserve it. |

### 8.2 Modify

| Asset | Change |
|---|---|
| `app/docker-compose.yaml` | Add `api`, `worker`, `migrate`; healthchecks; resource limits; secrets via env; named volumes for artifacts/workspaces. |
| `.github/workflows/ci.yml` | Split into backend tests, frontend tests, scanner adapter tests, security scans, and release. Pin actions by SHA. Add Gitleaks, Syft, OPA tests, Cosign verification/attestation. |
| `.gitignore` | Add Go binaries, `var/`, frontend build output, Terraform state, coverage. |
| `.semgrepignore` | Remove `.github/`; keep generated/vendor exclusions. |
| `README.md` | Rewrite as a truthful product README; link to architecture, roadmap, and local development. |
| `LICENSE` | Add the actual MIT text if MIT is intended. |

### 8.3 Deprecate

| Asset | Reason | Timing |
|---|---|---|
| Flask application and blueprints | Not a viable product backend; 252 LOC; no domain logic worth preserving. | Retire after Go API Phase 1 acceptance. |
| User CRUD API | Replaced by authentication and ownership-scoped resources. | Phase 1. |
| `db.create_all()` schema management | Replaced by SQL migrations. | Phase 1. |
| Root `requirements.txt` duplicate | CI uses `app/requirements.txt`; drift risk. | Remove with Flask retirement. |
| Empty placeholder files | Misleading; replace with real content in the relevant phase or delete. | Phase 1 for app-related; later for infra. |
| CI-only security steps as "product features" | Move into scanner adapters; CI remains for SupplyChainX's own supply chain. | Phases 3-6. |

### 8.4 Build from scratch

- Go backend, API, auth, config, logging, telemetry.
- PostgreSQL schema and migrations.
- Durable job queue and worker.
- Repository acquisition and workspace isolation.
- Scanner adapters: Syft, Trivy, Gitleaks, Cosign, OPA.
- Artifact storage abstraction.
- Findings, SBOM, policy, AI, and report services.
- Next.js frontend.
- Kubernetes execution.
- Cost-aware Terraform.
- GitHub Action integration.

---

## 9. Architectural Assessment

### 9.1 What is genuinely good

1. **CI security intent is correct.** OIDC instead of long-lived AWS keys, Trivy gating, SBOM generation, and keyless Cosign signing are the right primitives.
2. **Container runs as non-root.** A good default worth preserving.
3. **Local topology is sensible.** PostgreSQL and Redis are the right dependencies for the target product.
4. **The repository is small.** There is little legacy behavior to preserve, which makes a clean backend rewrite low-risk.
5. **No credentials were identified in the reviewed files.** The hardcoded AWS account ID and role name are identifiers, not credentials. No automated secret scan was run because Gitleaks was unavailable; this is a review observation, not a guarantee.

### 9.2 Why the Flask app should not be the target backend

- It has no domain model for scans, findings, SBOMs, or artifacts.
- It has no authentication or authorization.
- It has no migrations, job orchestration, or worker separation.
- Its tests assert only HTTP 200.
- Its only reusable behavior is a health endpoint and an app factory — both trivial to reimplement in Go.
- Extending it would require building a Python scanner orchestrator, then a Go backend later, or permanently diverging from the requested Go stack.

A strangler pattern is justified when a working system has valuable behavior to preserve. Here, the working behavior is a 252-line CRUD demo. A controlled rewrite in `backend/` is simpler, safer, and faster. The Flask app remains untouched until the Go API is proven, then is retired with approval.

### 9.3 Architectural problems to avoid repeating

1. **Documentation-driven development.** Empty files and aspirational README claims created a false impression of completeness. Every future capability must be labeled implemented, partial, or planned.
2. **No explicit state machine.** Scans need testable transitions, not implicit status updates scattered across handlers.
3. **No separation between control plane and execution.** The API must never clone repositories or run scanners.
4. **No artifact strategy.** SBOMs and raw reports must not live in PostgreSQL rows.
5. **No policy separation.** Severity thresholds and image rules belong in Rego, not Go conditionals.
6. **No trust model for signatures.** "Signed" is not "trusted." Verification needs identity, issuer, and policy.
7. **No AI grounding.** LLM output must be citation-backed and must degrade deterministically.
8. **No cost guardrails.** AWS resources must be optional and explicitly approved.

---

## 10. Migration Strategy

### 10.1 Guiding rules

- Preserve the repository and its history.
- Add the Go backend alongside the Flask app; do not rewrite in place.
- Keep the Flask app runnable until the Go API passes Phase 1 acceptance.
- Port CI security patterns before deleting the old workflow.
- Replace empty placeholders only when there is real content to put in them.
- Never claim a capability is implemented before it is tested.

### 10.2 Sequence

| Step | Action | Approval gate |
|---|---|---|
| 0 | This audit, target architecture, and roadmap. | **Current gate.** |
| 1 | Add `backend/` Go module, migrations, auth, repository/scan APIs, local Compose services, tests. Keep `app/` untouched but stop treating it as the product. | Phase 1 review. |
| 2 | Add worker, secure clone, workspace isolation, ecosystem detection. | Phase 2 review. |
| 3 | Add Syft adapter, SBOM persistence, artifact storage, download endpoints. | Phase 3 review. |
| 4 | Add Trivy adapter, finding normalization, summaries, filters. | Phase 4 review. |
| 5 | Add rootless image build, image scan, Cosign verification. | Phase 5 review. |
| 6 | Add OPA policies and violation reporting. | Phase 6 review. |
| 7 | Add retrieval, LLM provider, grounded explanations, fallback. | Phase 7 review. |
| 8 | Add Next.js frontend. | Phase 8 review. |
| 9 | Add Kubernetes Jobs execution. | Phase 9 review. |
| 10 | Add optional, cost-gated AWS Terraform. | Explicit budget approval. |
| 11 | Add GitHub Action and PR feedback. | Phase 11 review. |
| — | Retire Flask app, root requirements, and obsolete placeholders after Phase 1 acceptance and explicit approval. | Separate approval. |

### 10.3 Repository layout transition

Target layout (adapted from the requested structure, not forced onto existing directories):

```text
backend/                 new Go modular monolith
frontend/                new Next.js app (Phase 8)
infrastructure/
  terraform/             replace empty placeholders with cost-aware modules
  kubernetes/            replace empty placeholders (Phase 9)
  helm/                  replace empty placeholders (Phase 9)
security/
  policies/              Rego policies (Phase 6)
  trivy/                 Trivy configuration
  cosign/                verification policy examples
  examples/              intentionally vulnerable fixtures
integrations/
  github-action/         Phase 11
scripts/                 real developer/ops scripts
docs/                    truthful architecture, API, schema, runbooks
.github/workflows/       split CI, security, release
app/                     legacy Flask, retired after Phase 1
docker-compose.yml       root-level local stack (or keep app/ path and document)
Makefile                 real developer entry points
README.md                product README
```

The existing `app/docker-compose.yaml` can remain for the legacy app during transition; the new root Compose file should own the SupplyChainX stack. Avoid two competing "primary" Compose files long-term.

---

## 11. Recommended Target Decisions (Summary)

Detailed rationale is in `docs/ARCHITECTURE.md`.

| Decision | Recommendation | Why |
|---|---|---|
| Backend language | Go | Requested; strong concurrency, static binary, good security tooling. |
| HTTP framework | `chi` + `net/http` (Gin acceptable if preferred) | Idiomatic, testable, minimal magic; no framework lock-in. |
| Database access | `pgx/v5` + `sqlc` | Explicit SQL, type safety, no ORM surprises. |
| Migrations | `golang-migrate` with embedded SQL | Versioned, reversible, CI-testable. |
| Durable queue | PostgreSQL `FOR UPDATE SKIP LOCKED` | Transactional with scan state; no dual-write split brain. |
| Redis role | Cancellation, progress pub/sub, rate limiting, cache | Complements the durable queue without owning job truth. |
| Auth | Opaque sessions + hashed API tokens + Argon2id | Revocable, simple, browser- and CI-friendly. |
| Policy engine | OPA Go SDK + Rego files | In-process, testable, explainable, no shell. |
| Artifact storage | Interface: local FS + S3 | Local-first; S3 interchangeable in production. |
| AI retrieval | Structured OSV/NVD/GHSA first; no vector DB initially | Cheaper, grounded, measurable; add pgvector only if needed. |
| LLM | Configurable OpenAI-compatible provider; deterministic fallback | No hard dependency; graceful without a key. |
| Container builds | Rootless BuildKit, OCI/docker archive, feature-flagged | No host Docker socket; isolated and optional. |
| Frontend | Next.js + TypeScript + Tailwind + shadcn/ui + TanStack Query | Requested; no existing frontend to preserve. |
| Local execution | Separate API and worker processes/containers | Never run untrusted repository work in the API. |
| Kubernetes | One Job per scan, restricted security context | Isolation; introduced only after local reliability. |
| AWS | Deferred; S3/ECR first; EKS only with explicit budget approval | $99 budget cannot sustain a full stack for a month. |

---

## 12. Phase 0 Conclusion

### 12.1 What exists

A small Flask CRUD demo, a working Dockerfile/Compose topology (statically reviewed), and a CI workflow with real Trivy/Semgrep/Cosign/ECR steps. Two tests pass. The README describes a much larger system that does not exist.

### 12.2 What does not exist

Authentication, scan domain, workers, queue, SBOM persistence, vulnerability normalization, image analysis, signature verification, policy evaluation, AI, artifact storage, frontend, Kubernetes execution, AWS infrastructure, and GitHub integration.

### 12.3 Recommendation

Proceed with **Phase 1: Core Backend Foundation** as a new Go modular monolith under `backend/`, preserving the existing app until the new API is proven. Do not extend the Flask CRUD code. Do not provision AWS resources. Keep the CI security intent, but harden it (pinning, blocking scans, verification, attestation) as part of the relevant milestones.

### 12.4 Approval requested

Before any application code is written, confirm:

1. The Go rewrite-in-parallel strategy is acceptable.
2. The proposed backend stack (`chi`, `pgx`/`sqlc`, `golang-migrate`, PostgreSQL queue + Redis coordination) is acceptable.
3. Flask may be retired after Phase 1 acceptance (with a separate explicit deletion approval).
4. AWS remains deferred until Phase 10 and no billable resources are created without written approval.
5. Phase 1 scope in `docs/IMPLEMENTATION_ROADMAP.md` is the next milestone.

---

## Appendix A — Commands Used During Audit

```text
git log --oneline -20
git log --stat --oneline -30
git log --all --oneline --name-status --diff-filter=AD
git ls-files
find . -path ./.git -prune -o -type f -printf '%10s  %p\n'
python3 -m venv /tmp/opencode/scx-audit-venv
/tmp/opencode/scx-audit-venv/bin/pip install -r requirements.txt
cd app && /tmp/opencode/scx-audit-venv/bin/python -m pytest -q
# endpoint probes with Flask test_client (/, /health, /metrics, /users)
# module import probes (src.app, src.database.redis)
# tool availability checks (docker, trivy, syft, cosign, opa, semgrep, gitleaks, etc.)
```

## Appendix B — Audit Evidence Limits

- The Docker daemon was unavailable; image build and Compose runtime behavior were not executed.
- No live PostgreSQL or Redis server was available; database and cache behavior were not integration-tested.
- No GitHub Actions run was available; CI behavior is a static review.
- No AWS credentials were used; ECR/OIDC behavior was not verified.
- Terraform, Kubernetes, and Helm assets are empty and therefore cannot be validated.
- Scanner tools were not installed; scanner integrations do not exist to test.

These limits are why the audit distinguishes "implemented" from "documented" and "statically reviewed" from "verified."
