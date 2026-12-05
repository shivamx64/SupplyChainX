package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
)

const apiTokenPrefix = "scx_pat_"

// NewOpaqueToken returns a URL-safe random token and its SHA-256 hash. Only the
// hash is persisted; the raw token is returned to the caller exactly once.
func NewOpaqueToken(prefix string) (raw string, hash []byte, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", nil, fmt.Errorf("generate token: %w", err)
	}
	raw = prefix + base64.RawURLEncoding.EncodeToString(buf)
	return raw, HashToken(raw), nil
}

func HashToken(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

func NewAPIToken() (raw, prefix string, hash []byte, err error) {
	raw, hash, err = NewOpaqueToken(apiTokenPrefix)
	if err != nil {
		return "", "", nil, err
	}
	prefix = raw
	if len(prefix) > 16 {
		prefix = prefix[:16]
	}
	return raw, prefix, hash, nil
}

func IsAPIToken(raw string) bool {
	return strings.HasPrefix(raw, apiTokenPrefix)
}
