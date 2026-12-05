package auth

import (
	"context"
	"slices"

	"github.com/google/uuid"
)

type AuthType string

const (
	AuthTypeSession  AuthType = "session"
	AuthTypeAPIToken AuthType = "api_token"
)

type Principal struct {
	UserID        uuid.UUID
	Email         string
	Role          string
	AuthType      AuthType
	Scopes        []string
	SessionID     *uuid.UUID
	TokenID       *uuid.UUID
	CSRFTokenHash []byte
}

func (p Principal) HasScope(scope string) bool {
	if p.AuthType == AuthTypeSession {
		return true
	}
	return slices.Contains(p.Scopes, scope) || slices.Contains(p.Scopes, "*")
}

type principalKey struct{}

func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}
