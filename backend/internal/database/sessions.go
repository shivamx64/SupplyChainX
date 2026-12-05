package database

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Store) CreateSession(ctx context.Context, session Session) error {
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO sessions (id, user_id, token_hash, csrf_token_hash, expires_at, user_agent, ip_hash)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, session.ID, session.UserID, session.TokenHash, session.CSRFTokenHash,
		session.ExpiresAt, session.UserAgent, session.IPHash)
	return err
}

// GetSessionWithUser resolves a session token hash to its session and user.
// Expired sessions and disabled users are treated as not found.
func (s *Store) GetSessionWithUser(ctx context.Context, tokenHash []byte) (Session, User, error) {
	session := Session{}
	user := User{}
	err := s.Pool.QueryRow(ctx, `
		SELECT
			s.id, s.user_id, s.token_hash, s.csrf_token_hash, s.expires_at,
			s.created_at, s.last_seen_at, s.user_agent, s.ip_hash,
			u.id, u.email, u.password_hash, u.display_name, u.role,
			u.created_at, u.updated_at, u.disabled_at
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1
		  AND s.expires_at > now()
		  AND u.disabled_at IS NULL
	`, tokenHash).Scan(
		&session.ID, &session.UserID, &session.TokenHash, &session.CSRFTokenHash,
		&session.ExpiresAt, &session.CreatedAt, &session.LastSeenAt, &session.UserAgent,
		&session.IPHash,
		&user.ID, &user.Email, &user.PasswordHash, &user.DisplayName, &user.Role,
		&user.CreatedAt, &user.UpdatedAt, &user.DisabledAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Session{}, User{}, ErrNotFound
		}
		return Session{}, User{}, err
	}
	return session, user, nil
}

func (s *Store) TouchSession(ctx context.Context, id uuid.UUID) error {
	_, err := s.Pool.Exec(ctx, `UPDATE sessions SET last_seen_at = now() WHERE id = $1`, id)
	return err
}

func (s *Store) DeleteSession(ctx context.Context, id uuid.UUID) error {
	tag, err := s.Pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	tag, err := s.Pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= now()`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (s *Store) DeleteSessionByTokenHash(ctx context.Context, tokenHash []byte) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, tokenHash)
	return err
}
