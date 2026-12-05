package database

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Store) CreateAPIToken(ctx context.Context, token APIToken) (APIToken, error) {
	err := s.Pool.QueryRow(ctx, `
		INSERT INTO api_tokens (id, user_id, name, token_prefix, token_hash, scopes, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, user_id, name, token_prefix, token_hash, scopes, expires_at,
		          last_used_at, revoked_at, created_at
	`, token.ID, token.UserID, token.Name, token.TokenPrefix, token.TokenHash,
		token.Scopes, token.ExpiresAt).Scan(
		&token.ID, &token.UserID, &token.Name, &token.TokenPrefix, &token.TokenHash,
		&token.Scopes, &token.ExpiresAt, &token.LastUsedAt, &token.RevokedAt, &token.CreatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return APIToken{}, ErrDuplicate
		}
		return APIToken{}, err
	}
	return token, nil
}

// GetAPITokenWithUser resolves a token hash to its token and user. Revoked and
// expired tokens are treated as not found.
func (s *Store) GetAPITokenWithUser(ctx context.Context, tokenHash []byte) (APIToken, User, error) {
	token := APIToken{}
	user := User{}
	err := s.Pool.QueryRow(ctx, `
		SELECT
			t.id, t.user_id, t.name, t.token_prefix, t.token_hash, t.scopes,
			t.expires_at, t.last_used_at, t.revoked_at, t.created_at,
			u.id, u.email, u.password_hash, u.display_name, u.role,
			u.created_at, u.updated_at, u.disabled_at
		FROM api_tokens t
		JOIN users u ON u.id = t.user_id
		WHERE t.token_hash = $1
		  AND t.revoked_at IS NULL
		  AND (t.expires_at IS NULL OR t.expires_at > now())
		  AND u.disabled_at IS NULL
	`, tokenHash).Scan(
		&token.ID, &token.UserID, &token.Name, &token.TokenPrefix, &token.TokenHash,
		&token.Scopes, &token.ExpiresAt, &token.LastUsedAt, &token.RevokedAt, &token.CreatedAt,
		&user.ID, &user.Email, &user.PasswordHash, &user.DisplayName, &user.Role,
		&user.CreatedAt, &user.UpdatedAt, &user.DisabledAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return APIToken{}, User{}, ErrNotFound
		}
		return APIToken{}, User{}, err
	}
	return token, user, nil
}

func (s *Store) TouchAPIToken(ctx context.Context, id uuid.UUID) error {
	_, err := s.Pool.Exec(ctx, `UPDATE api_tokens SET last_used_at = now() WHERE id = $1`, id)
	return err
}

func (s *Store) ListAPITokens(ctx context.Context, userID uuid.UUID) ([]APIToken, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id, user_id, name, token_prefix, token_hash, scopes, expires_at,
		       last_used_at, revoked_at, created_at
		FROM api_tokens
		WHERE user_id = $1 AND revoked_at IS NULL
		ORDER BY created_at DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tokens := make([]APIToken, 0)
	for rows.Next() {
		var token APIToken
		if err := rows.Scan(
			&token.ID, &token.UserID, &token.Name, &token.TokenPrefix, &token.TokenHash,
			&token.Scopes, &token.ExpiresAt, &token.LastUsedAt, &token.RevokedAt, &token.CreatedAt,
		); err != nil {
			return nil, err
		}
		tokens = append(tokens, token)
	}
	return tokens, rows.Err()
}

func (s *Store) RevokeAPIToken(ctx context.Context, userID, tokenID uuid.UUID) error {
	tag, err := s.Pool.Exec(ctx, `
		UPDATE api_tokens
		SET revoked_at = now()
		WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL
	`, tokenID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
