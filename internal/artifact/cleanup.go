package artifact

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/tracelet-sh/tracelet/internal/blob"
	"github.com/tracelet-sh/tracelet/internal/store"
)

// cleanupBatch is how many files or chunks one round deletes.
const cleanupBatch = 500

type CleanupStore interface {
	DeleteUnusedBundles(ctx context.Context, before time.Time) (int64, error)
	MarkUnusedBlobs(ctx context.Context) error
	ClaimUnusedBlobs(ctx context.Context, before time.Time, limit int) ([]store.BlobRef, error)
	DeleteBlobs(ctx context.Context, blobs []store.BlobRef) error
	DeleteExpiredUploadChunks(ctx context.Context, before time.Time, limit int) ([]store.ChunkRef, error)
}

// Cleaner deletes bundles no longer used, the stored files no bundle uses, and the parts of
// uploads never finished. Running it on several instances at once is harmless.
type Cleaner struct {
	Store  CleanupStore
	Blobs  blob.Store
	Logger *slog.Logger
	// Retention is how long a bundle is kept after it last resolved an event.
	Retention time.Duration
	// Expiry is how long unfinished uploads and unused files wait to be deleted.
	Expiry time.Duration
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

type CleanupResult struct {
	Bundles int64
	Files   int64
	Bytes   int64
	Chunks  int64
}

// Clean runs one round of deletions and logs what it deleted.
func (c *Cleaner) Clean(ctx context.Context) error {
	res, err := c.clean(ctx)
	if res != (CleanupResult{}) {
		c.Logger.Info("deleted unused source maps", slog.Int64("bundles", res.Bundles), slog.Int64("files", res.Files),
			slog.Int64("stored_bytes", res.Bytes), slog.Int64("upload_chunks", res.Chunks))
	}
	return err
}

func (c *Cleaner) clean(ctx context.Context) (CleanupResult, error) {
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	var res CleanupResult
	n, err := c.Store.DeleteUnusedBundles(ctx, now().Add(-c.Retention))
	res.Bundles = n
	if err != nil {
		return res, err
	}
	if err := c.Store.MarkUnusedBlobs(ctx); err != nil {
		return res, err
	}
	var errs []error
	for ctx.Err() == nil {
		claimed, err := c.Store.ClaimUnusedBlobs(ctx, now().Add(-c.Expiry), cleanupBatch)
		if err != nil {
			errs = append(errs, err)
			break
		}
		if len(claimed) == 0 {
			break
		}
		keys := make([]string, len(claimed))
		for i, b := range claimed {
			keys[i] = blob.FileKey(b.OrganizationID, b.SHA256)
		}
		// The rows go only once the bytes are gone; until then, uploads store these files anew.
		if err := c.Blobs.Delete(ctx, keys...); err != nil {
			errs = append(errs, err)
			break
		}
		if err := c.Store.DeleteBlobs(ctx, claimed); err != nil {
			errs = append(errs, err)
			break
		}
		res.Files += int64(len(claimed))
		for _, b := range claimed {
			res.Bytes += b.StoredSize
		}
		if len(claimed) < cleanupBatch {
			break
		}
	}
	for ctx.Err() == nil {
		chunks, err := c.Store.DeleteExpiredUploadChunks(ctx, now().Add(-c.Expiry), cleanupBatch)
		if err != nil {
			errs = append(errs, err)
			break
		}
		if len(chunks) == 0 {
			break
		}
		res.Chunks += int64(len(chunks))
		keys := make([]string, len(chunks))
		for i, ch := range chunks {
			keys[i] = blob.ChunkKey(ch.OrganizationID, ch.Checksum)
		}
		// Bytes left behind by a failure here are only wasted space: an upload that sends the
		// chunk again stores it anew.
		if err := c.Blobs.Delete(ctx, keys...); err != nil {
			errs = append(errs, err)
			break
		}
		if len(chunks) < cleanupBatch {
			break
		}
	}
	return res, errors.Join(errs...)
}
