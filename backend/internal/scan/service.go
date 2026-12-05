package scan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/auth"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/database"
)

var (
	ErrInvalidInput = errors.New("invalid scan input")
	ErrNotFound     = errors.New("scan not found")
	ErrInvalidState = errors.New("scan is already in a terminal state")

	idempotencyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
	branchPattern      = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,255}$`)
	commitPattern      = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)
	profilePattern     = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)
)

type Service struct {
	store *database.Store
	auth  *auth.Service
}

func NewService(store *database.Store, authService *auth.Service) *Service {
	return &Service{store: store, auth: authService}
}

type CreateInput struct {
	RepositoryID   uuid.UUID
	Branch         *string
	CommitSHA      *string
	Profile        string
	IdempotencyKey string
}

type CreateResult struct {
	Scan         database.Scan
	Deduplicated bool
}

func (s *Service) Create(ctx context.Context, userID uuid.UUID, input CreateInput) (CreateResult, error) {
	if !idempotencyPattern.MatchString(input.IdempotencyKey) {
		return CreateResult{}, fmt.Errorf("%w: Idempotency-Key must be 1-128 characters using letters, digits, dot, colon, underscore, or hyphen", ErrInvalidInput)
	}
	if err := s.validateBranch(input.Branch); err != nil {
		return CreateResult{}, err
	}
	if input.CommitSHA != nil && !commitPattern.MatchString(*input.CommitSHA) {
		return CreateResult{}, fmt.Errorf("%w: commit_sha must be 7-40 hexadecimal characters", ErrInvalidInput)
	}
	profile := strings.TrimSpace(input.Profile)
	if profile == "" {
		profile = "default"
	}
	if !profilePattern.MatchString(profile) {
		return CreateResult{}, fmt.Errorf("%w: profile must be 1-32 lowercase letters, digits, or hyphens", ErrInvalidInput)
	}

	if _, err := s.store.GetRepository(ctx, userID, input.RepositoryID); err != nil {
		if errors.Is(err, database.ErrNotFound) {
			return CreateResult{}, ErrNotFound
		}
		return CreateResult{}, err
	}

	// Check idempotency before consuming rate-limit budget so a replay is
	// always safe and cheap.
	existing, err := s.store.GetScanByIdempotencyKey(ctx, userID, input.IdempotencyKey)
	if err == nil {
		return CreateResult{Scan: existing, Deduplicated: true}, nil
	}
	if !errors.Is(err, database.ErrNotFound) {
		return CreateResult{}, err
	}

	if err := s.auth.AllowScanCreation(ctx, userID); err != nil {
		if errors.Is(err, auth.ErrRateLimited) {
			return CreateResult{}, auth.ErrRateLimited
		}
		return CreateResult{}, err
	}

	configBytes, err := json.Marshal(map[string]string{"profile": profile})
	if err != nil {
		return CreateResult{}, err
	}
	configHash := sha256.Sum256(configBytes)

	scanID := uuid.New()
	scan := database.Scan{
		ID:             scanID,
		RepositoryID:   input.RepositoryID,
		RequestedBy:    userID,
		Status:         string(StatusPending),
		CurrentStage:   string(StageCloning),
		CommitSHA:      input.CommitSHA,
		Branch:         input.Branch,
		ScanConfig:     configBytes,
		ConfigHash:     hex.EncodeToString(configHash[:]),
		IdempotencyKey: &input.IdempotencyKey,
		Summary:        json.RawMessage(`{}`),
	}
	stages := NewStages(scanID)

	if err := s.store.CreateScanWithStages(ctx, scan, stages); err != nil {
		if errors.Is(err, database.ErrDuplicate) {
			existing, getErr := s.store.GetScanByIdempotencyKey(ctx, userID, input.IdempotencyKey)
			if getErr != nil {
				return CreateResult{}, getErr
			}
			return CreateResult{Scan: existing, Deduplicated: true}, nil
		}
		return CreateResult{}, err
	}

	created, err := s.store.GetScan(ctx, userID, scanID)
	if err != nil {
		return CreateResult{}, err
	}
	return CreateResult{Scan: created}, nil
}

func (s *Service) Get(ctx context.Context, userID, scanID uuid.UUID) (database.Scan, error) {
	scan, err := s.store.GetScan(ctx, userID, scanID)
	if err != nil {
		if errors.Is(err, database.ErrNotFound) {
			return database.Scan{}, ErrNotFound
		}
		return database.Scan{}, err
	}
	return scan, nil
}

type ListInput struct {
	Limit        int
	Offset       int
	RepositoryID *uuid.UUID
	Status       *string
}

func (s *Service) List(ctx context.Context, userID uuid.UUID, input ListInput) ([]database.Scan, error) {
	if input.Limit <= 0 || input.Limit > 100 {
		input.Limit = 50
	}
	if input.Offset < 0 {
		input.Offset = 0
	}
	if input.Status != nil {
		switch Status(*input.Status) {
		case StatusPending, StatusRunning, StatusCompleted, StatusPartiallyCompleted, StatusFailed, StatusCancelled:
		default:
			return nil, fmt.Errorf("%w: unsupported status filter", ErrInvalidInput)
		}
	}
	return s.store.ListScans(ctx, userID, input.Limit, input.Offset, input.RepositoryID, input.Status)
}

func (s *Service) Cancel(ctx context.Context, userID, scanID uuid.UUID) (database.Scan, error) {
	scan, err := s.store.CancelScan(ctx, userID, scanID)
	if err != nil {
		switch {
		case errors.Is(err, database.ErrNotFound):
			return database.Scan{}, ErrNotFound
		case errors.Is(err, database.ErrInvalidState):
			return database.Scan{}, ErrInvalidState
		default:
			return database.Scan{}, err
		}
	}
	return scan, nil
}

func (s *Service) validateBranch(branch *string) error {
	if branch == nil {
		return nil
	}
	value := strings.TrimSpace(*branch)
	if value == "" {
		return fmt.Errorf("%w: branch must not be empty", ErrInvalidInput)
	}
	if strings.HasPrefix(value, "-") || strings.Contains(value, "..") || strings.Contains(value, "//") {
		return fmt.Errorf("%w: branch name is invalid", ErrInvalidInput)
	}
	if !branchPattern.MatchString(value) {
		return fmt.Errorf("%w: branch name contains unsupported characters", ErrInvalidInput)
	}
	*branch = value
	return nil
}
