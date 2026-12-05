package auth

import (
	"strings"
	"testing"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("unexpected hash format: %q", hash)
	}
	ok, err := VerifyPassword(hash, "correct horse battery staple")
	if err != nil || !ok {
		t.Fatalf("VerifyPassword correct = %v, %v", ok, err)
	}
	ok, err = VerifyPassword(hash, "wrong password")
	if err != nil {
		t.Fatalf("VerifyPassword wrong: %v", err)
	}
	if ok {
		t.Fatal("wrong password verified")
	}
}

func TestPasswordHashIsSalted(t *testing.T) {
	first, err := HashPassword("same password value")
	if err != nil {
		t.Fatal(err)
	}
	second, err := HashPassword("same password value")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("hashes are identical; salt is not random")
	}
}

func TestVerifyRejectsMalformedHashes(t *testing.T) {
	cases := []string{
		"",
		"plaintext",
		"$argon2i$v=19$m=65536,t=3,p=2$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=0,t=3,p=2$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=65536,t=3,p=2$!!!$aGFzaA",
	}
	for _, hash := range cases {
		if _, err := VerifyPassword(hash, "password"); err == nil {
			t.Fatalf("expected error for %q", hash)
		}
	}
}

func TestOpaqueTokenAndAPIToken(t *testing.T) {
	raw, hash, err := NewOpaqueToken("scx_sess_")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(raw, "scx_sess_") {
		t.Fatalf("unexpected token prefix: %q", raw)
	}
	if len(hash) != 32 {
		t.Fatalf("hash length = %d", len(hash))
	}
	if string(HashToken(raw)) != string(hash) {
		t.Fatal("hash mismatch")
	}

	apiRaw, prefix, apiHash, err := NewAPIToken()
	if err != nil {
		t.Fatal(err)
	}
	if !IsAPIToken(apiRaw) {
		t.Fatalf("token is not an API token: %q", apiRaw)
	}
	if len(prefix) != 16 || !strings.HasPrefix(apiRaw, prefix) {
		t.Fatalf("unexpected prefix %q for %q", prefix, apiRaw)
	}
	if len(apiHash) != 32 {
		t.Fatalf("hash length = %d", len(apiHash))
	}
	if IsAPIToken("scx_sess_abc") {
		t.Fatal("session token accepted as API token")
	}
}
