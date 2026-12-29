package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
)

// ProjectBundle is a bundle as a project's settings list it.
type ProjectBundle struct {
	ID        int64
	BundleID  string
	Release   string
	Dist      string
	FileCount int64
	Size      int64
	// DebugIDs counts the distinct debug IDs of its files.
	DebugIDs int64
	// Projects counts the projects it serves, this one included.
	Projects   int64
	TokenName  string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

type BundleStats struct {
	Bundles int64
	Size    int64
}

// BundleFile is a file of a bundle, as its details list it.
type BundleFile struct {
	Path    string
	URL     string
	Type    string
	DebugID string
	Size    int64
}

// ProjectBundles returns up to limit of a project's bundles, newest first, starting after the
// bundle with ID before; 0 starts at the newest.
func (q *queries) ProjectBundles(ctx context.Context, projectID, before int64, limit int) ([]ProjectBundle, error) {
	query := `
		SELECT b.id, b.bundle_id, b.release, b.dist, b.file_count, b.size, b.created_at, b.last_used_at, t.name,
			(SELECT count(DISTINCT f.debug_id) FROM artifact_files f WHERE f.bundle_id = b.id),
			(SELECT count(*) FROM artifact_bundle_projects o WHERE o.bundle_id = b.id)
		FROM artifact_bundles b
		JOIN artifact_bundle_projects bp ON bp.bundle_id = b.id
		LEFT JOIN api_tokens t ON t.id = b.token_id
		WHERE bp.project_id = ?`
	args := []any{projectID}
	if before > 0 {
		query += ` AND b.id < ?`
		args = append(args, before)
	}
	rows, err := q.query(ctx, query+` ORDER BY b.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ProjectBundle
	for rows.Next() {
		var (
			b               ProjectBundle
			bundleID, token sql.NullString
			created         int64
			lastUsed        sql.NullInt64
		)
		err := rows.Scan(&b.ID, &bundleID, &b.Release, &b.Dist, &b.FileCount, &b.Size, &created, &lastUsed, &token,
			&b.DebugIDs, &b.Projects)
		if err != nil {
			return nil, err
		}
		b.BundleID, b.TokenName = bundleID.String, token.String
		b.CreatedAt, b.LastUsedAt = db.FromMillis(created), nullMillis(lastUsed)
		out = append(out, b)
	}
	return out, rows.Err()
}

func (q *queries) ProjectBundleStats(ctx context.Context, projectID int64) (BundleStats, error) {
	var s BundleStats
	err := q.queryRow(ctx, `
		SELECT count(*), coalesce(sum(b.size), 0) FROM artifact_bundles b
		JOIN artifact_bundle_projects bp ON bp.bundle_id = b.id WHERE bp.project_id = ?`, projectID).Scan(&s.Bundles, &s.Size)
	return s, err
}

// ProjectBundleFiles returns up to limit files of a bundle the project uses, by URL, and how
// many it has. It returns ErrNotFound for a bundle the project does not use.
func (q *queries) ProjectBundleFiles(ctx context.Context, projectID, bundleID int64, limit int) ([]BundleFile, int64, error) {
	var total int64
	err := q.queryRow(ctx, `
		SELECT b.file_count FROM artifact_bundles b
		JOIN artifact_bundle_projects bp ON bp.bundle_id = b.id WHERE bp.project_id = ? AND b.id = ?`,
		projectID, bundleID).Scan(&total)
	if err != nil {
		return nil, 0, notFound(err)
	}
	rows, err := q.query(ctx, `
		SELECT path, url, type, debug_id, size FROM artifact_files WHERE bundle_id = ? ORDER BY url, path LIMIT ?`,
		bundleID, limit)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	var out []BundleFile
	for rows.Next() {
		var (
			f       BundleFile
			debugID sql.NullString
		)
		if err := rows.Scan(&f.Path, &f.URL, &f.Type, &debugID, &f.Size); err != nil {
			return nil, 0, err
		}
		f.DebugID = debugID.String
		out = append(out, f)
	}
	return out, total, rows.Err()
}

// RemoveProjectBundle stops a bundle serving a project, and deletes it once it serves none.
// Its files are deleted by the janitor later, unless another bundle uses them.
func (s *Store) RemoveProjectBundle(ctx context.Context, projectID, bundleID int64) error {
	return s.tx(ctx, func(q *queries) error {
		err := affectedOne(q.exec(ctx, `DELETE FROM artifact_bundle_projects WHERE bundle_id = ? AND project_id = ?`,
			bundleID, projectID))
		if err != nil {
			return err
		}
		_, err = q.exec(ctx, `
			DELETE FROM artifact_bundles WHERE id = ?
			AND NOT EXISTS (SELECT 1 FROM artifact_bundle_projects WHERE bundle_id = ?)`, bundleID, bundleID)
		return err
	})
}
