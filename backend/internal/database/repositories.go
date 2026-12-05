package database

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Store) CreateRepository(ctx context.Context, repo Repository) (Repository, error) {
	err := s.Pool.QueryRow(ctx, `
		INSERT INTO repositories (
			id, owner_id, provider, owner_name, repo_name, canonical_url,
			default_branch, github_repo_id, is_private
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, owner_id, provider, owner_name, repo_name, canonical_url,
		          default_branch, github_repo_id, is_private, created_at, updated_at
	`, repo.ID, repo.OwnerID, repo.Provider, repo.OwnerName, repo.RepoName,
		repo.CanonicalURL, repo.DefaultBranch, repo.GitHubRepoID, repo.IsPrivate).Scan(
		&repo.ID, &repo.OwnerID, &repo.Provider, &repo.OwnerName, &repo.RepoName,
		&repo.CanonicalURL, &repo.DefaultBranch, &repo.GitHubRepoID, &repo.IsPrivate,
		&repo.CreatedAt, &repo.UpdatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return Repository{}, ErrDuplicate
		}
		return Repository{}, err
	}
	return repo, nil
}

func (s *Store) ListRepositories(ctx context.Context, ownerID uuid.UUID, limit, offset int) ([]Repository, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id, owner_id, provider, owner_name, repo_name, canonical_url,
		       default_branch, github_repo_id, is_private, created_at, updated_at
		FROM repositories
		WHERE owner_id = $1 AND deleted_at IS NULL
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3
	`, ownerID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	repos := make([]Repository, 0)
	for rows.Next() {
		var repo Repository
		if err := rows.Scan(
			&repo.ID, &repo.OwnerID, &repo.Provider, &repo.OwnerName, &repo.RepoName,
			&repo.CanonicalURL, &repo.DefaultBranch, &repo.GitHubRepoID, &repo.IsPrivate,
			&repo.CreatedAt, &repo.UpdatedAt,
		); err != nil {
			return nil, err
		}
		repos = append(repos, repo)
	}
	return repos, rows.Err()
}

func (s *Store) GetRepository(ctx context.Context, ownerID, repoID uuid.UUID) (Repository, error) {
	repo := Repository{}
	err := s.Pool.QueryRow(ctx, `
		SELECT id, owner_id, provider, owner_name, repo_name, canonical_url,
		       default_branch, github_repo_id, is_private, created_at, updated_at
		FROM repositories
		WHERE id = $1 AND owner_id = $2 AND deleted_at IS NULL
	`, repoID, ownerID).Scan(
		&repo.ID, &repo.OwnerID, &repo.Provider, &repo.OwnerName, &repo.RepoName,
		&repo.CanonicalURL, &repo.DefaultBranch, &repo.GitHubRepoID, &repo.IsPrivate,
		&repo.CreatedAt, &repo.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Repository{}, ErrNotFound
		}
		return Repository{}, err
	}
	return repo, nil
}

// DeleteRepository soft-deletes a repository. Historical scans remain intact.
// Repositories with pending or running scans cannot be deleted.
func (s *Store) DeleteRepository(ctx context.Context, ownerID, repoID uuid.UUID) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var active bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM scans
			WHERE repository_id = $1 AND status IN ('PENDING', 'RUNNING')
		)
	`, repoID).Scan(&active); err != nil {
		return err
	}
	if active {
		return ErrActiveScans
	}

	tag, err := tx.Exec(ctx, `
		UPDATE repositories
		SET deleted_at = now(), updated_at = now()
		WHERE id = $1 AND owner_id = $2 AND deleted_at IS NULL
	`, repoID, ownerID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return tx.Commit(ctx)
}
