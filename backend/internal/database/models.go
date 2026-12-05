package database

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type User struct {
	ID           uuid.UUID  `json:"id"`
	Email        string     `json:"email"`
	PasswordHash string     `json:"-"`
	DisplayName  string     `json:"display_name"`
	Role         string     `json:"role"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	DisabledAt   *time.Time `json:"-"`
}

type Session struct {
	ID            uuid.UUID
	UserID        uuid.UUID
	TokenHash     []byte
	CSRFTokenHash []byte
	ExpiresAt     time.Time
	CreatedAt     time.Time
	LastSeenAt    time.Time
	UserAgent     string
	IPHash        []byte
}

type APIToken struct {
	ID          uuid.UUID  `json:"id"`
	UserID      uuid.UUID  `json:"-"`
	Name        string     `json:"name"`
	TokenPrefix string     `json:"token_prefix"`
	TokenHash   []byte     `json:"-"`
	Scopes      []string   `json:"scopes"`
	ExpiresAt   *time.Time `json:"expires_at"`
	LastUsedAt  *time.Time `json:"last_used_at"`
	RevokedAt   *time.Time `json:"-"`
	CreatedAt   time.Time  `json:"created_at"`
}

type Repository struct {
	ID            uuid.UUID `json:"id"`
	OwnerID       uuid.UUID `json:"-"`
	Provider      string    `json:"provider"`
	OwnerName     string    `json:"owner_name"`
	RepoName      string    `json:"repo_name"`
	CanonicalURL  string    `json:"canonical_url"`
	DefaultBranch *string   `json:"default_branch"`
	GitHubRepoID  *int64    `json:"github_repo_id,omitempty"`
	IsPrivate     bool      `json:"is_private"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type Scan struct {
	ID                  uuid.UUID       `json:"id"`
	RepositoryID        uuid.UUID       `json:"repository_id"`
	RequestedBy         uuid.UUID       `json:"-"`
	Status              string          `json:"status"`
	CurrentStage        string          `json:"current_stage"`
	CommitSHA           *string         `json:"commit_sha"`
	Branch              *string         `json:"branch"`
	ScanConfig          json.RawMessage `json:"scan_config"`
	ConfigHash          string          `json:"config_hash"`
	IdempotencyKey      *string         `json:"-"`
	PolicyBundleVersion *string         `json:"policy_bundle_version"`
	StartedAt           *time.Time      `json:"started_at"`
	FinishedAt          *time.Time      `json:"finished_at"`
	CancelRequestedAt   *time.Time      `json:"cancel_requested_at"`
	ErrorCode           *string         `json:"error_code"`
	ErrorMessage        *string         `json:"error_message"`
	Summary             json.RawMessage `json:"summary"`
	CreatedAt           time.Time       `json:"created_at"`
	UpdatedAt           time.Time       `json:"updated_at"`
	Stages              []ScanStage     `json:"stages,omitempty"`
}

type ScanStage struct {
	ID           uuid.UUID       `json:"id"`
	ScanID       uuid.UUID       `json:"-"`
	Position     int             `json:"position"`
	Stage        string          `json:"stage"`
	Status       string          `json:"status"`
	Attempt      int             `json:"attempt"`
	MaxAttempts  int             `json:"max_attempts"`
	Required     bool            `json:"required"`
	StartedAt    *time.Time      `json:"started_at"`
	FinishedAt   *time.Time      `json:"finished_at"`
	HeartbeatAt  *time.Time      `json:"-"`
	ErrorCode    *string         `json:"error_code"`
	ErrorMessage *string         `json:"error_message"`
	Metrics      json.RawMessage `json:"metrics"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

type Claim struct {
	StageID     uuid.UUID
	ScanID      uuid.UUID
	Stage       string
	Attempt     int
	MaxAttempts int
	Required    bool
}
