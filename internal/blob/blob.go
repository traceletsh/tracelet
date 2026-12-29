// Package blob keeps the bytes of uploaded files, in the database or in an S3-compatible
// store. What the bytes are, and who they belong to, is recorded in the database either way:
// a store only maps keys to bytes.
package blob

import (
	"context"
	"errors"
	"fmt"

	"github.com/tracelet-sh/tracelet/internal/config"
	"github.com/tracelet-sh/tracelet/internal/db"
)

var ErrNotFound = errors.New("blob not found")

type Store interface {
	// Put stores data under key, replacing what was there.
	Put(ctx context.Context, key string, data []byte) error
	// Get returns ErrNotFound for a key that holds nothing.
	Get(ctx context.Context, key string) ([]byte, error)
	// Delete removes keys; ones that hold nothing are skipped.
	Delete(ctx context.Context, keys ...string) error
	// Check reports whether the store can be reached, so a server can refuse to start without it.
	Check(ctx context.Context) error
}

// FileKey is where a file of an organization is kept, by the SHA-256 of its content.
func FileKey(orgID int64, sha256 string) string {
	return fmt.Sprintf("orgs/%d/files/%s", orgID, sha256)
}

// ChunkKey is where a part of an upload waits to be assembled, by its SHA-1, which is how
// sentry-cli names chunks.
func ChunkKey(orgID int64, sha1 string) string {
	return fmt.Sprintf("orgs/%d/chunks/%s", orgID, sha1)
}

// Open returns the store the configuration asks for.
func Open(cfg config.Storage, d *db.DB) (Store, error) {
	if cfg.Backend == config.StorageS3 {
		return NewS3(cfg.S3)
	}
	return NewDatabase(d), nil
}
