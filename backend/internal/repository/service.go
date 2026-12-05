package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/database"
)

var (
	ErrInvalidURL = errors.New("invalid repository URL")
	ErrDuplicate  = errors.New("repository already registered")
	ErrNotFound   = errors.New("repository not found")
	ErrActiveScan = errors.New("repository has an active scan")
)

type Service struct {
	store *database.Store
}

func NewService(store *database.Store) *Service {
	return &Service{store: store}
}

func (s *Service) Validate(raw string) (Parsed, error) {
	parsed, err := ParseGitHubURL(raw)
	if err != nil {
		return Parsed{}, fmt.Errorf("%w: %s", ErrInvalidURL, err)
	}
	return parsed, nil
}

func (s *Service) Create(ctx context.Context, ownerID uuid.UUID, raw string) (database.Repository, error) {
	parsed, err := s.Validate(raw)
	if err != nil {
		return database.Repository{}, err
	}
	repo, err := s.store.CreateRepository(ctx, database.Repository{
		ID:           uuid.New(),
		OwnerID:      ownerID,
		Provider:     "github",
		OwnerName:    parsed.Owner,
		RepoName:     parsed.Name,
		CanonicalURL: parsed.CanonicalURL,
		IsPrivate:    false,
	})
	if err != nil {
		if errors.Is(err, database.ErrDuplicate) {
			return database.Repository{}, ErrDuplicate
		}
		return database.Repository{}, err
	}
	return repo, nil
}

func (s *Service) List(ctx context.Context, ownerID uuid.UUID, limit, offset int) ([]database.Repository, error) {
	return s.store.ListRepositories(ctx, ownerID, limit, offset)
}

func (s *Service) Get(ctx context.Context, ownerID, repoID uuid.UUID) (database.Repository, error) {
	repo, err := s.store.GetRepository(ctx, ownerID, repoID)
	if err != nil {
		if errors.Is(err, database.ErrNotFound) {
			return database.Repository{}, ErrNotFound
		}
		return database.Repository{}, err
	}
	return repo, nil
}

func (s *Service) Delete(ctx context.Context, ownerID, repoID uuid.UUID) error {
	err := s.store.DeleteRepository(ctx, ownerID, repoID)
	switch {
	case errors.Is(err, database.ErrActiveScans):
		return ErrActiveScan
	case errors.Is(err, database.ErrNotFound):
		return ErrNotFound
	default:
		return err
	}
}
