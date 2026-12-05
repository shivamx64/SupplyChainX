package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/config"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/database"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrEmailTaken         = errors.New("email already registered")
	ErrRateLimited        = errors.New("rate limit exceeded")
	ErrInvalidInput       = errors.New("invalid input")
	ErrForbidden          = errors.New("forbidden")
)

var allowedScopes = map[string]struct{}{
	"scans:read":  {},
	"scans:write": {},
	"repos:read":  {},
	"repos:write": {},
	"tokens:read": {},
}

var rateLimitScript = redis.NewScript(`
local current = redis.call("INCR", KEYS[1])
if current == 1 then
  redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
return current
`)

type Service struct {
	store  *database.Store
	redis  *redis.Client
	cfg    config.Config
	logger *slog.Logger
}

func NewService(store *database.Store, redisClient *redis.Client, cfg config.Config, logger *slog.Logger) *Service {
	return &Service{store: store, redis: redisClient, cfg: cfg, logger: logger}
}

func (s *Service) Register(ctx context.Context, email, password, displayName string) (database.User, error) {
	normalized, err := NormalizeEmail(email)
	if err != nil {
		return database.User{}, err
	}
	if err := ValidatePassword(password); err != nil {
		return database.User{}, err
	}
	displayName = strings.TrimSpace(displayName)
	if len(displayName) > 100 {
		return database.User{}, fmt.Errorf("%w: display name must be at most 100 characters", ErrInvalidInput)
	}

	hash, err := HashPassword(password)
	if err != nil {
		return database.User{}, err
	}
	user, err := s.store.CreateUser(ctx, normalized, hash, displayName, "user")
	if err != nil {
		if errors.Is(err, database.ErrDuplicate) {
			return database.User{}, ErrEmailTaken
		}
		return database.User{}, err
	}
	return user, nil
}

type LoginResult struct {
	User         database.User
	SessionToken string
	CSRFToken    string
	ExpiresAt    time.Time
}

func (s *Service) Login(ctx context.Context, email, password, userAgent, clientIP string) (LoginResult, error) {
	normalized, err := NormalizeEmail(email)
	if err != nil {
		// Do not reveal whether the email format or the account was the problem.
		return LoginResult{}, ErrInvalidCredentials
	}

	allowed, err := s.allow(ctx, loginRateKey(clientIP, normalized), s.cfg.LoginRateLimit, s.cfg.LoginRateWindow)
	if err != nil {
		return LoginResult{}, fmt.Errorf("login rate limit: %w", err)
	}
	if !allowed {
		return LoginResult{}, ErrRateLimited
	}

	user, err := s.store.GetUserByEmail(ctx, normalized)
	if err != nil {
		if errors.Is(err, database.ErrNotFound) {
			return LoginResult{}, ErrInvalidCredentials
		}
		return LoginResult{}, err
	}
	if user.DisabledAt != nil {
		return LoginResult{}, ErrInvalidCredentials
	}
	ok, err := VerifyPassword(user.PasswordHash, password)
	if err != nil {
		return LoginResult{}, fmt.Errorf("verify password: %w", err)
	}
	if !ok {
		return LoginResult{}, ErrInvalidCredentials
	}

	sessionToken, sessionHash, err := NewOpaqueToken("scx_sess_")
	if err != nil {
		return LoginResult{}, err
	}
	csrfToken, csrfHash, err := NewOpaqueToken("")
	if err != nil {
		return LoginResult{}, err
	}

	expiresAt := time.Now().UTC().Add(s.cfg.SessionTTL)
	session := database.Session{
		ID:            uuid.New(),
		UserID:        user.ID,
		TokenHash:     sessionHash,
		CSRFTokenHash: csrfHash,
		ExpiresAt:     expiresAt,
		UserAgent:     truncate(userAgent, 512),
		IPHash:        hashIP(clientIP),
	}
	if err := s.store.CreateSession(ctx, session); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{
		User:         user,
		SessionToken: sessionToken,
		CSRFToken:    csrfToken,
		ExpiresAt:    expiresAt,
	}, nil
}

func (s *Service) AuthenticateSession(ctx context.Context, rawToken string) (Principal, error) {
	if rawToken == "" {
		return Principal{}, database.ErrNotFound
	}
	session, user, err := s.store.GetSessionWithUser(ctx, HashToken(rawToken))
	if err != nil {
		return Principal{}, err
	}
	if err := s.store.TouchSession(ctx, session.ID); err != nil {
		s.logger.Warn("failed to touch session", "error", err, "session_id", session.ID)
	}
	sessionID := session.ID
	return Principal{
		UserID:        user.ID,
		Email:         user.Email,
		Role:          user.Role,
		AuthType:      AuthTypeSession,
		SessionID:     &sessionID,
		CSRFTokenHash: session.CSRFTokenHash,
	}, nil
}

func (s *Service) AuthenticateAPIToken(ctx context.Context, rawToken string) (Principal, error) {
	if rawToken == "" || !IsAPIToken(rawToken) {
		return Principal{}, database.ErrNotFound
	}
	token, user, err := s.store.GetAPITokenWithUser(ctx, HashToken(rawToken))
	if err != nil {
		return Principal{}, err
	}
	if err := s.store.TouchAPIToken(ctx, token.ID); err != nil {
		s.logger.Warn("failed to touch API token", "error", err, "token_id", token.ID)
	}
	tokenID := token.ID
	return Principal{
		UserID:   user.ID,
		Email:    user.Email,
		Role:     user.Role,
		AuthType: AuthTypeAPIToken,
		Scopes:   token.Scopes,
		TokenID:  &tokenID,
	}, nil
}

func (s *Service) Logout(ctx context.Context, sessionID uuid.UUID) error {
	return s.store.DeleteSession(ctx, sessionID)
}

type CreateTokenInput struct {
	Name      string
	Scopes    []string
	ExpiresIn *time.Duration
}

func (s *Service) CreateAPIToken(ctx context.Context, userID uuid.UUID, input CreateTokenInput) (database.APIToken, string, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 100 {
		return database.APIToken{}, "", fmt.Errorf("%w: token name must be between 1 and 100 characters", ErrInvalidInput)
	}
	scopes := input.Scopes
	if len(scopes) == 0 {
		scopes = []string{"scans:read", "scans:write", "repos:read", "repos:write"}
	}
	for _, scope := range scopes {
		if _, ok := allowedScopes[scope]; !ok {
			return database.APIToken{}, "", fmt.Errorf("%w: unsupported scope %q", ErrInvalidInput, scope)
		}
	}

	var expiresAt *time.Time
	if input.ExpiresIn != nil {
		if *input.ExpiresIn < time.Hour || *input.ExpiresIn > 365*24*time.Hour {
			return database.APIToken{}, "", fmt.Errorf("%w: token expiry must be between 1 hour and 365 days", ErrInvalidInput)
		}
		t := time.Now().UTC().Add(*input.ExpiresIn)
		expiresAt = &t
	}

	raw, prefix, hash, err := NewAPIToken()
	if err != nil {
		return database.APIToken{}, "", err
	}
	token, err := s.store.CreateAPIToken(ctx, database.APIToken{
		ID:          uuid.New(),
		UserID:      userID,
		Name:        name,
		TokenPrefix: prefix,
		TokenHash:   hash,
		Scopes:      scopes,
		ExpiresAt:   expiresAt,
	})
	if err != nil {
		return database.APIToken{}, "", err
	}
	return token, raw, nil
}

func (s *Service) ListAPITokens(ctx context.Context, userID uuid.UUID) ([]database.APIToken, error) {
	return s.store.ListAPITokens(ctx, userID)
}

func (s *Service) RevokeAPIToken(ctx context.Context, userID, tokenID uuid.UUID) error {
	return s.store.RevokeAPIToken(ctx, userID, tokenID)
}

func (s *Service) AllowScanCreation(ctx context.Context, userID uuid.UUID) error {
	allowed, err := s.allow(ctx, "auth:scan:"+userID.String(), s.cfg.ScanRateLimit, s.cfg.ScanRateWindow)
	if err != nil {
		return fmt.Errorf("scan rate limit: %w", err)
	}
	if !allowed {
		return ErrRateLimited
	}
	return nil
}

func (s *Service) allow(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	count, err := rateLimitScript.Run(ctx, s.redis, []string{key}, window.Milliseconds()).Int64()
	if err != nil {
		return false, err
	}
	return count <= int64(limit), nil
}

func NormalizeEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if email == "" || len(email) > 254 {
		return "", fmt.Errorf("%w: email is required and must be at most 254 characters", ErrInvalidInput)
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || !strings.Contains(email, "@") {
		return "", fmt.Errorf("%w: email is invalid", ErrInvalidInput)
	}
	return email, nil
}

func ValidatePassword(password string) error {
	if len(password) < 12 || len(password) > 128 {
		return fmt.Errorf("%w: password must be between 12 and 128 characters", ErrInvalidInput)
	}
	if strings.TrimSpace(password) == "" {
		return fmt.Errorf("%w: password must not be whitespace", ErrInvalidInput)
	}
	return nil
}

func loginRateKey(clientIP, email string) string {
	sum := sha256.Sum256([]byte(clientIP + "|" + email))
	return "auth:login:" + hex.EncodeToString(sum[:])
}

func hashIP(ip string) []byte {
	if strings.TrimSpace(ip) == "" {
		return nil
	}
	sum := sha256.Sum256([]byte(ip))
	return sum[:]
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
