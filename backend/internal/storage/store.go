package storage

import (
	"context"
	"errors"
	"io"
	"time"
)

var ErrNotFound = errors.New("artifact not found")
var ErrInvalidKey = errors.New("invalid artifact key")
var ErrTooLarge = errors.New("artifact exceeds size limit")

type Object struct {
	Key         string
	ContentType string
	SizeBytes   int64
	SHA256      string
	ModifiedAt  time.Time
}

type PutOptions struct {
	ContentType string
	MaxBytes    int64
}

// Store is the artifact storage boundary. Phase 1 ships the local filesystem
// implementation; S3 will implement the same interface in a later phase.
type Store interface {
	Put(ctx context.Context, key string, r io.Reader, opts PutOptions) (Object, error)
	Get(ctx context.Context, key string) (io.ReadCloser, Object, error)
	Delete(ctx context.Context, key string) error
	Stat(ctx context.Context, key string) (Object, error)
	Health(ctx context.Context) error
}
