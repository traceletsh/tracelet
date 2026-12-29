package store

import (
	"context"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
)

// Deleting stored files safely, against uploads that use them at the same time:
//
//  1. MarkUnusedBlobs notes when the janitor first finds a file no bundle uses.
//  2. ClaimUnusedBlobs marks those unused for long enough as deleting. An upload clears the
//     unused mark on each file it uses, in the transaction that records its bundle, and fails
//     on a file marked deleting or gone. StoredBlobs fails too while any file is being deleted,
//     so an upload never stores bytes the janitor is about to delete; it tries again later.
//  3. The janitor deletes the bytes of the claimed files, then DeleteBlobs their rows. Once a
//     row is gone no janitor deletes those bytes, so an upload can store them anew.
//
// The checks that decide what to claim are on the blobs row itself, so Postgres evaluates them
// again when an upload changed the row first.

// BlobRef names a stored file.
type BlobRef struct {
	OrganizationID int64
	SHA256         string
	StoredSize     int64
}

// ChunkRef names a part of an upload.
type ChunkRef struct {
	OrganizationID int64
	Checksum       string
}

// DeleteUnusedBundles deletes bundles not used to resolve an event since before (not uploaded
// since, for those never used) and bundles left serving no project.
func (s *Store) DeleteUnusedBundles(ctx context.Context, before time.Time) (int64, error) {
	cutoff := db.Millis(before)
	return s.deleteChunks(ctx, `
		DELETE FROM artifact_bundles WHERE id IN (
			SELECT b.id FROM artifact_bundles b
			WHERE coalesce(b.last_used_at, b.created_at) < ?
			OR NOT EXISTS (SELECT 1 FROM artifact_bundle_projects bp WHERE bp.bundle_id = b.id)
			LIMIT ?)`, cutoff)
}

const unusedBlob = `NOT EXISTS (
	SELECT 1 FROM artifact_files f WHERE f.organization_id = blobs.organization_id AND f.sha256 = blobs.sha256)`

// MarkUnusedBlobs notes the files no bundle uses from now, and clears the note on those used
// again.
func (s *Store) MarkUnusedBlobs(ctx context.Context) error {
	if _, err := s.exec(ctx, `UPDATE blobs SET unused_since = ? WHERE unused_since IS NULL AND NOT deleting AND `+unusedBlob,
		s.nowMillis()); err != nil {
		return err
	}
	_, err := s.exec(ctx, `UPDATE blobs SET unused_since = NULL WHERE unused_since IS NOT NULL AND NOT deleting AND NOT `+unusedBlob)
	return err
}

// ClaimUnusedBlobs marks up to limit files unused since before as deleting and returns them,
// with those a janitor claimed before but did not finish deleting.
func (s *Store) ClaimUnusedBlobs(ctx context.Context, before time.Time, limit int) ([]BlobRef, error) {
	cutoff := db.Millis(before)
	rows, err := s.writeQuery(ctx, `
		UPDATE blobs SET deleting = TRUE
		WHERE (deleting OR unused_since < ?) AND (organization_id, sha256) IN (
			SELECT organization_id, sha256 FROM blobs
			WHERE deleting OR (unused_since < ? AND `+unusedBlob+`)
			LIMIT ?)
		RETURNING organization_id, sha256, stored_size`, cutoff, cutoff, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []BlobRef
	for rows.Next() {
		var b BlobRef
		if err := rows.Scan(&b.OrganizationID, &b.SHA256, &b.StoredSize); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// DeleteBlobs deletes the rows of claimed files whose bytes are deleted.
func (s *Store) DeleteBlobs(ctx context.Context, blobs []BlobRef) error {
	return s.tx(ctx, func(q *queries) error {
		for _, b := range blobs {
			_, err := q.exec(ctx, `DELETE FROM blobs WHERE organization_id = ? AND sha256 = ? AND deleting`,
				b.OrganizationID, b.SHA256)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteExpiredUploadChunks deletes the records of up to limit parts of uploads received
// before before and never assembled, and returns them so their bytes can be deleted too.
func (s *Store) DeleteExpiredUploadChunks(ctx context.Context, before time.Time, limit int) ([]ChunkRef, error) {
	cutoff := db.Millis(before)
	rows, err := s.writeQuery(ctx, `
		DELETE FROM upload_chunks
		WHERE created_at < ? AND (organization_id, checksum) IN (
			SELECT organization_id, checksum FROM upload_chunks WHERE created_at < ? LIMIT ?)
		RETURNING organization_id, checksum`, cutoff, cutoff, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ChunkRef
	for rows.Next() {
		var c ChunkRef
		if err := rows.Scan(&c.OrganizationID, &c.Checksum); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
