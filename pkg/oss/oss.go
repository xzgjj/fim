// Package oss provides the private object-storage port used by the file
// service. The only production binding is app/file/rpc/oss (S3-compatible
// MinIO) implemented on the standard library; tests may substitute a fake.
package oss

import (
	"context"
	"errors"
	"io"
	"time"
)

// ErrNotFound is returned when the object does not exist.
var ErrNotFound = errors.New("oss: object not found")

// Store is the object-storage port consumed by the file service.
type Store interface {
	// PutObject streams r (exactly size bytes when size >= 0) to bucket/key.
	// The caller must close r when it returns an error.
	PutObject(ctx context.Context, bucket, key string, r io.Reader, size int64, contentType string) error
	// RemoveObject deletes bucket/key. Missing objects are not an error.
	RemoveObject(ctx context.Context, bucket, key string) error
	// PresignGet returns a short-lived signed inline GET URL and its expiry time.
	PresignGet(bucket, key string, ttl time.Duration, contentType string, now time.Time) (string, time.Time, error)
	// PresignDownload returns a short-lived signed GET URL that forces an
	// attachment response carrying filename as the browser-saved file name.
	PresignDownload(bucket, key string, ttl time.Duration, contentType, filename string, now time.Time) (string, time.Time, error)
	// EnsureBucket creates the bucket when missing; private access only.
	EnsureBucket(ctx context.Context, bucket string) error
}
