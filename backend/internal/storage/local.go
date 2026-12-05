package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type Local struct {
	root string
}

func NewLocal(root string) (*Local, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve artifact directory: %w", err)
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return nil, fmt.Errorf("create artifact directory: %w", err)
	}
	return &Local{root: abs}, nil
}

func (l *Local) Put(ctx context.Context, key string, r io.Reader, opts PutOptions) (Object, error) {
	if err := validateKey(key); err != nil {
		return Object{}, err
	}
	full, err := l.path(key)
	if err != nil {
		return Object{}, err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		return Object{}, err
	}

	tmp, err := os.CreateTemp(filepath.Dir(full), ".upload-*")
	if err != nil {
		return Object{}, err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()

	reader := r
	if opts.MaxBytes > 0 {
		reader = io.LimitReader(r, opts.MaxBytes+1)
	}
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, hash), reader)
	if err != nil {
		return Object{}, err
	}
	if opts.MaxBytes > 0 && written > opts.MaxBytes {
		return Object{}, ErrTooLarge
	}
	if err := tmp.Sync(); err != nil {
		return Object{}, err
	}
	if err := tmp.Chmod(0o600); err != nil {
		return Object{}, err
	}
	if err := tmp.Close(); err != nil {
		return Object{}, err
	}
	if err := os.Rename(tmpName, full); err != nil {
		return Object{}, err
	}

	info, err := os.Stat(full)
	if err != nil {
		return Object{}, err
	}
	return Object{
		Key:         key,
		ContentType: opts.ContentType,
		SizeBytes:   written,
		SHA256:      hex.EncodeToString(hash.Sum(nil)),
		ModifiedAt:  info.ModTime(),
	}, nil
}

func (l *Local) Get(ctx context.Context, key string) (io.ReadCloser, Object, error) {
	if err := validateKey(key); err != nil {
		return nil, Object{}, err
	}
	full, err := l.path(key)
	if err != nil {
		return nil, Object{}, err
	}
	f, err := os.Open(full) //nolint:gosec // key is validated by validateKey and path containment
	if err != nil {
		if os.IsNotExist(err) {
			return nil, Object{}, ErrNotFound
		}
		return nil, Object{}, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, Object{}, err
	}
	return f, Object{Key: key, SizeBytes: info.Size(), ModifiedAt: info.ModTime()}, nil
}

func (l *Local) Delete(ctx context.Context, key string) error {
	if err := validateKey(key); err != nil {
		return err
	}
	full, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(full); err != nil {
		if os.IsNotExist(err) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

func (l *Local) Stat(ctx context.Context, key string) (Object, error) {
	if err := validateKey(key); err != nil {
		return Object{}, err
	}
	full, err := l.path(key)
	if err != nil {
		return Object{}, err
	}
	info, err := os.Stat(full)
	if err != nil {
		if os.IsNotExist(err) {
			return Object{}, ErrNotFound
		}
		return Object{}, err
	}
	return Object{Key: key, SizeBytes: info.Size(), ModifiedAt: info.ModTime()}, nil
}

func (l *Local) Health(ctx context.Context) error {
	f, err := os.CreateTemp(l.root, ".health-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := f.Write([]byte("ok")); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func (l *Local) path(key string) (string, error) {
	full := filepath.Join(l.root, filepath.FromSlash(key))
	rel, err := filepath.Rel(l.root, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", ErrInvalidKey
	}
	return full, nil
}

func validateKey(key string) error {
	if key == "" || len(key) > 1024 {
		return ErrInvalidKey
	}
	if strings.HasPrefix(key, "/") || strings.HasPrefix(key, "\\") || filepath.IsAbs(key) {
		return ErrInvalidKey
	}
	if strings.Contains(key, "\\") || strings.Contains(key, "\x00") {
		return ErrInvalidKey
	}
	for _, part := range strings.Split(key, "/") {
		if part == "" || part == "." || part == ".." {
			return ErrInvalidKey
		}
	}
	return nil
}

var _ Store = (*Local)(nil)
