package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestLocalPutGetStatDelete(t *testing.T) {
	store, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	obj, err := store.Put(ctx, "scans/abc/sbom.json", strings.NewReader(`{"components":[]}`), PutOptions{
		ContentType: "application/json",
		MaxBytes:    1024,
	})
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	if obj.SizeBytes != 17 {
		t.Fatalf("size = %d", obj.SizeBytes)
	}
	if len(obj.SHA256) != 64 {
		t.Fatalf("sha256 = %q", obj.SHA256)
	}

	reader, got, err := store.Get(ctx, "scans/abc/sbom.json")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer func() { _ = reader.Close() }()
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, []byte(`{"components":[]}`)) {
		t.Fatalf("content = %q", data)
	}
	if got.SizeBytes != obj.SizeBytes {
		t.Fatalf("stat size = %d", got.SizeBytes)
	}

	stat, err := store.Stat(ctx, "scans/abc/sbom.json")
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if stat.SizeBytes != obj.SizeBytes {
		t.Fatalf("stat size = %d", stat.SizeBytes)
	}

	if err := store.Delete(ctx, "scans/abc/sbom.json"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, _, err := store.Get(ctx, "scans/abc/sbom.json"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if err := store.Delete(ctx, "scans/abc/sbom.json"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestLocalRejectsUnsafeKeys(t *testing.T) {
	store, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, key := range []string{
		"",
		"/etc/passwd",
		"../escape",
		"a/../../escape",
		"a//b",
		"./a",
		`a\b`,
		"a\x00b",
	} {
		if _, err := store.Put(ctx, key, strings.NewReader("x"), PutOptions{}); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("key %q: expected ErrInvalidKey, got %v", key, err)
		}
	}
}

func TestLocalEnforcesSizeLimit(t *testing.T) {
	store, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Put(context.Background(), "big.bin", strings.NewReader("12345"), PutOptions{MaxBytes: 4})
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("expected ErrTooLarge, got %v", err)
	}
}

func TestLocalHealth(t *testing.T) {
	store, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Health(context.Background()); err != nil {
		t.Fatalf("Health: %v", err)
	}
}
