package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
)

// ArtifactBundle is one upload of built files and their source maps.
type ArtifactBundle struct {
	ID             int64
	OrganizationID int64
	// Checksum is the SHA-1 of the uploaded archive; the same archive is stored once.
	Checksum string
	// BundleID is the ID sentry-cli 2 gives a bundle, empty from other uploaders.
	BundleID   string
	Release    string
	Dist       string
	FileCount  int64
	Size       int64
	TokenID    *int64
	ProjectIDs []int64
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

type NewArtifactBundle struct {
	OrganizationID int64
	Checksum       string
	BundleID       string
	Release        string
	Dist           string
	Size           int64
	TokenID        *int64
	ProjectIDs     []int64
	Files          []NewArtifactFile
}

// NewArtifactFile is a file of a bundle. Its bytes are stored by then, under the
// organization's key for SHA256.
type NewArtifactFile struct {
	Path       string
	URL        string
	Type       string
	DebugID    string
	SourceMap  string
	SHA256     string
	Size       int64
	StoredSize int64
}

// SaveUploadChunk records a part of an upload whose bytes are stored. A part sent again
// counts as new, so the janitor does not delete it while its upload is under way.
func (q *queries) SaveUploadChunk(ctx context.Context, orgID int64, checksum string, size int64) error {
	_, err := q.exec(ctx, `
		INSERT INTO upload_chunks (organization_id, checksum, size, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (organization_id, checksum) DO UPDATE SET size = excluded.size, created_at = excluded.created_at`,
		orgID, checksum, size, q.nowMillis())
	return err
}

// UploadChunkSizes returns the size of each of checksums the organization has uploaded;
// those it has not are left out.
func (q *queries) UploadChunkSizes(ctx context.Context, orgID int64, checksums []string) (map[string]int64, error) {
	out := make(map[string]int64, len(checksums))
	for _, batch := range batches(checksums) {
		rows, err := q.query(ctx, `SELECT checksum, size FROM upload_chunks WHERE organization_id = ? AND checksum IN (`+
			placeholders(len(batch))+`)`, append([]any{orgID}, batch...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var c string
			var n int64
			if err := rows.Scan(&c, &n); err != nil {
				_ = rows.Close()
				return nil, err
			}
			out[c] = n
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (q *queries) DeleteUploadChunks(ctx context.Context, orgID int64, checksums []string) error {
	for _, batch := range batches(checksums) {
		_, err := q.exec(ctx, `DELETE FROM upload_chunks WHERE organization_id = ? AND checksum IN (`+
			placeholders(len(batch))+`)`, append([]any{orgID}, batch...)...)
		if err != nil {
			return err
		}
	}
	return nil
}

// StoredBlobs reports which of the SHA-256 sums the organization already has a file for. It
// returns ErrBlobUnavailable if the janitor is deleting any of them: storing such a file
// before the deletion is over would see it deleted too.
func (q *queries) StoredBlobs(ctx context.Context, orgID int64, sums []string) (map[string]bool, error) {
	out := make(map[string]bool, len(sums))
	for _, batch := range batches(sums) {
		rows, err := q.query(ctx, `SELECT sha256, deleting FROM blobs WHERE organization_id = ? AND sha256 IN (`+
			placeholders(len(batch))+`)`, append([]any{orgID}, batch...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var (
				s        string
				deleting bool
			)
			if err := rows.Scan(&s, &deleting); err != nil {
				_ = rows.Close()
				return nil, err
			}
			if deleting {
				_ = rows.Close()
				return nil, ErrBlobUnavailable
			}
			out[s] = true
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

const bundleSelect = `
	SELECT id, organization_id, checksum, bundle_id, release, dist, file_count, size, token_id, created_at, last_used_at
	FROM artifact_bundles`

func (q *queries) scanBundle(ctx context.Context, row *sql.Row) (ArtifactBundle, error) {
	var (
		b               ArtifactBundle
		bundleID        sql.NullString
		token, lastUsed sql.NullInt64
		created         int64
	)
	err := row.Scan(&b.ID, &b.OrganizationID, &b.Checksum, &bundleID, &b.Release, &b.Dist, &b.FileCount, &b.Size,
		&token, &created, &lastUsed)
	if err != nil {
		return ArtifactBundle{}, notFound(err)
	}
	b.BundleID, b.CreatedAt, b.LastUsedAt = bundleID.String, db.FromMillis(created), nullMillis(lastUsed)
	if token.Valid {
		b.TokenID = &token.Int64
	}
	rows, err := q.query(ctx, `SELECT project_id FROM artifact_bundle_projects WHERE bundle_id = ? ORDER BY project_id`, b.ID)
	if err != nil {
		return ArtifactBundle{}, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return ArtifactBundle{}, err
		}
		b.ProjectIDs = append(b.ProjectIDs, id)
	}
	return b, rows.Err()
}

func (q *queries) ArtifactBundleByChecksum(ctx context.Context, orgID int64, checksum string) (ArtifactBundle, error) {
	return q.scanBundle(ctx, q.queryRow(ctx, bundleSelect+` WHERE organization_id = ? AND checksum = ?`, orgID, checksum))
}

// LinkArtifactBundle makes a bundle also serve projects, for an archive uploaded again with
// other projects.
func (q *queries) LinkArtifactBundle(ctx context.Context, bundleID int64, projectIDs []int64) error {
	for _, p := range projectIDs {
		_, err := q.exec(ctx, `
			INSERT INTO artifact_bundle_projects (bundle_id, project_id) VALUES (?, ?)
			ON CONFLICT (bundle_id, project_id) DO NOTHING`, bundleID, p)
		if err != nil {
			return err
		}
	}
	return nil
}

// CreateArtifactBundle records a bundle, its projects, its files and the blobs they use, in
// one transaction. It returns ErrConflict when the organization already has the archive, as
// happens when two uploads of it race, and ErrBlobUnavailable when a file it did not store
// again has since been deleted, or is being deleted.
func (s *Store) CreateArtifactBundle(ctx context.Context, n NewArtifactBundle) (ArtifactBundle, error) {
	var b ArtifactBundle
	err := s.tx(ctx, func(q *queries) error {
		now := q.nowMillis()
		for _, f := range n.Files {
			if err := q.useBlob(ctx, n.OrganizationID, f, now); err != nil {
				return err
			}
		}
		var id int64
		err := q.writeRow(ctx, `
			INSERT INTO artifact_bundles (organization_id, checksum, bundle_id, release, dist, file_count, size, token_id, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			RETURNING id`, n.OrganizationID, n.Checksum, nullString(n.BundleID), n.Release, n.Dist, len(n.Files), n.Size,
			nullInt64(n.TokenID), now).Scan(&id)
		if err != nil {
			return conflict(err)
		}
		if err := q.LinkArtifactBundle(ctx, id, n.ProjectIDs); err != nil {
			return err
		}
		for _, f := range n.Files {
			_, err := q.exec(ctx, `
				INSERT INTO artifact_files (bundle_id, path, url, type, debug_id, sourcemap, organization_id, sha256, size)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, f.Path, f.URL, f.Type, nullString(f.DebugID), nullString(f.SourceMap),
				n.OrganizationID, f.SHA256, f.Size)
			if err != nil {
				return err
			}
		}
		b, err = q.scanBundle(ctx, q.queryRow(ctx, bundleSelect+` WHERE id = ?`, id))
		return err
	})
	return b, err
}

// useBlob records that a new bundle uses a file, which also keeps the janitor from deleting
// it. A file the upload stored has StoredSize set; one it found stored has not, and must still
// be there, not being deleted.
func (q *queries) useBlob(ctx context.Context, orgID int64, f NewArtifactFile, now int64) error {
	res, err := q.exec(ctx, `UPDATE blobs SET unused_since = NULL WHERE organization_id = ? AND sha256 = ? AND NOT deleting`,
		orgID, f.SHA256)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	if f.StoredSize == 0 {
		return ErrBlobUnavailable
	}
	// A conflict here is a row claimed for deletion since StoredBlobs looked.
	err = affectedOne(q.exec(ctx, `
		INSERT INTO blobs (organization_id, sha256, size, stored_size, created_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (organization_id, sha256) DO NOTHING`, orgID, f.SHA256, f.Size, f.StoredSize, now))
	if errors.Is(err, ErrNotFound) {
		return ErrBlobUnavailable
	}
	return err
}

// sqlBatch keeps the parameters of one IN list well under SQLite's limit.
const sqlBatch = 500

func batches(values []string) [][]any {
	var out [][]any
	for len(values) > 0 {
		n := min(len(values), sqlBatch)
		batch := make([]any, n)
		for i, v := range values[:n] {
			batch[i] = v
		}
		out = append(out, batch)
		values = values[n:]
	}
	return out
}
