-- Phase 1 core schema: users, auth, repositories, scans, stages, artifacts,
-- scan events, and worker heartbeats. Scanner-specific tables are added in
-- later migrations.

CREATE TABLE users (
    id uuid PRIMARY KEY,
    email text NOT NULL,
    password_hash text NOT NULL,
    display_name text NOT NULL DEFAULT '',
    role text NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'admin')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    disabled_at timestamptz
);

CREATE UNIQUE INDEX users_email_lower_uidx ON users (lower(email));

CREATE TABLE sessions (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash bytea NOT NULL UNIQUE,
    csrf_token_hash bytea NOT NULL,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    user_agent text NOT NULL DEFAULT '',
    ip_hash bytea
);

CREATE INDEX sessions_user_id_idx ON sessions (user_id);
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at);

CREATE TABLE api_tokens (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name text NOT NULL,
    token_prefix text NOT NULL,
    token_hash bytea NOT NULL UNIQUE,
    scopes text[] NOT NULL DEFAULT '{}',
    expires_at timestamptz,
    last_used_at timestamptz,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX api_tokens_user_id_idx ON api_tokens (user_id);

CREATE TABLE repositories (
    id uuid PRIMARY KEY,
    owner_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider text NOT NULL DEFAULT 'github' CHECK (provider IN ('github')),
    owner_name text NOT NULL,
    repo_name text NOT NULL,
    canonical_url text NOT NULL,
    default_branch text,
    github_repo_id bigint,
    is_private boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz
);

CREATE UNIQUE INDEX repositories_owner_url_uidx
    ON repositories (owner_id, canonical_url)
    WHERE deleted_at IS NULL;
CREATE INDEX repositories_owner_id_idx ON repositories (owner_id) WHERE deleted_at IS NULL;

CREATE TABLE scans (
    id uuid PRIMARY KEY,
    repository_id uuid NOT NULL REFERENCES repositories(id) ON DELETE RESTRICT,
    requested_by uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    status text NOT NULL CHECK (status IN ('PENDING', 'RUNNING', 'COMPLETED', 'PARTIALLY_COMPLETED', 'FAILED', 'CANCELLED')),
    current_stage text NOT NULL CHECK (current_stage IN (
        'CLONING', 'ANALYZING', 'SBOM_GENERATION', 'VULNERABILITY_SCANNING',
        'IMAGE_BUILD', 'IMAGE_SCANNING', 'SIGNATURE_VERIFICATION',
        'POLICY_EVALUATION', 'AI_ANALYSIS', 'REPORT_GENERATION', 'COMPLETED'
    )),
    commit_sha text,
    branch text,
    scan_config jsonb NOT NULL DEFAULT '{}'::jsonb,
    config_hash text NOT NULL,
    idempotency_key text,
    policy_bundle_version text,
    started_at timestamptz,
    finished_at timestamptz,
    cancel_requested_at timestamptz,
    error_code text,
    error_message text,
    summary jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX scans_idempotency_key_uidx
    ON scans (requested_by, idempotency_key)
    WHERE idempotency_key IS NOT NULL;
CREATE INDEX scans_repository_id_idx ON scans (repository_id);
CREATE INDEX scans_status_idx ON scans (status, created_at);

CREATE TABLE scan_stages (
    id uuid PRIMARY KEY,
    scan_id uuid NOT NULL REFERENCES scans(id) ON DELETE CASCADE,
    position int NOT NULL,
    stage text NOT NULL CHECK (stage IN (
        'CLONING', 'ANALYZING', 'SBOM_GENERATION', 'VULNERABILITY_SCANNING',
        'IMAGE_BUILD', 'IMAGE_SCANNING', 'SIGNATURE_VERIFICATION',
        'POLICY_EVALUATION', 'AI_ANALYSIS', 'REPORT_GENERATION'
    )),
    status text NOT NULL CHECK (status IN ('PENDING', 'RUNNING', 'SUCCEEDED', 'FAILED', 'SKIPPED', 'CANCELLED')),
    attempt int NOT NULL DEFAULT 0,
    max_attempts int NOT NULL DEFAULT 2,
    required boolean NOT NULL,
    started_at timestamptz,
    finished_at timestamptz,
    heartbeat_at timestamptz,
    error_code text,
    error_message text,
    metrics jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (scan_id, stage),
    UNIQUE (scan_id, position)
);

CREATE INDEX scan_stages_claim_idx ON scan_stages (status, created_at);
CREATE INDEX scan_stages_scan_id_idx ON scan_stages (scan_id);

CREATE TABLE artifacts (
    id uuid PRIMARY KEY,
    scan_id uuid NOT NULL REFERENCES scans(id) ON DELETE CASCADE,
    kind text NOT NULL,
    storage_backend text NOT NULL,
    storage_key text NOT NULL,
    content_type text NOT NULL,
    size_bytes bigint NOT NULL,
    sha256 text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz,
    UNIQUE (scan_id, kind, sha256)
);

CREATE TABLE scan_events (
    id bigserial PRIMARY KEY,
    scan_id uuid NOT NULL REFERENCES scans(id) ON DELETE CASCADE,
    stage text,
    level text NOT NULL,
    message text NOT NULL,
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX scan_events_scan_id_idx ON scan_events (scan_id, created_at);

CREATE TABLE worker_heartbeats (
    worker_id text PRIMARY KEY,
    version text NOT NULL,
    started_at timestamptz NOT NULL,
    last_seen_at timestamptz NOT NULL,
    capacity int NOT NULL,
    active_jobs int NOT NULL DEFAULT 0
);
