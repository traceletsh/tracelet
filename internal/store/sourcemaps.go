package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
)

// ArtifactFile is an uploaded file, as finding source maps needs it.
type ArtifactFile struct {
	BundleID int64
	URL      string
	Type     string
	DebugID  string
	// SourceMap is the source map a minified file names, relative to the file.
	SourceMap      string
	OrganizationID int64
	SHA256         string
	Size           int64
}

const (
	FileMinifiedSource = "minified_source"
	FileSourceMap      = "source_map"
)

const artifactFileSelect = `
	SELECT f.bundle_id, f.url, f.type, f.debug_id, f.sourcemap, f.organization_id, f.sha256, f.size
	FROM artifact_files f
	JOIN artifact_bundles b ON b.id = f.bundle_id
	JOIN artifact_bundle_projects bp ON bp.bundle_id = f.bundle_id AND bp.project_id = ?`

// The newest upload of a file wins, as a build that uploads again means to replace it.
const newestBundleFirst = ` ORDER BY b.created_at DESC, b.id DESC, f.id`

// ProjectHasArtifacts reports whether any bundle was uploaded for the project, which is when
// looking up source maps for its events is worth it.
func (q *queries) ProjectHasArtifacts(ctx context.Context, projectID int64) (bool, error) {
	var one int
	err := q.queryRow(ctx, `SELECT 1 FROM artifact_bundle_projects WHERE project_id = ? LIMIT 1`, projectID).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

// ArtifactFilesByDebugID returns the files of the project's bundles with these debug IDs.
func (q *queries) ArtifactFilesByDebugID(ctx context.Context, projectID int64, debugIDs []string) ([]ArtifactFile, error) {
	var out []ArtifactFile
	for _, batch := range batches(debugIDs) {
		files, err := q.artifactFiles(ctx, artifactFileSelect+` WHERE f.debug_id IN (`+placeholders(len(batch))+`)`+newestBundleFirst,
			append([]any{projectID}, batch...)...)
		if err != nil {
			return nil, err
		}
		out = append(out, files...)
	}
	return out, nil
}

// ArtifactFilesByURL returns the files with these URLs in the project's bundles of a release
// and dist.
func (q *queries) ArtifactFilesByURL(ctx context.Context, projectID int64, release, dist string, urls []string) ([]ArtifactFile, error) {
	var out []ArtifactFile
	for _, batch := range batches(urls) {
		files, err := q.artifactFiles(ctx, artifactFileSelect+` WHERE b.release = ? AND b.dist = ? AND f.url IN (`+
			placeholders(len(batch))+`)`+newestBundleFirst, append([]any{projectID, release, dist}, batch...)...)
		if err != nil {
			return nil, err
		}
		out = append(out, files...)
	}
	return out, nil
}

// BundleSourceMaps returns the source maps of a bundle with these URLs.
func (q *queries) BundleSourceMaps(ctx context.Context, bundleID int64, urls []string) ([]ArtifactFile, error) {
	var out []ArtifactFile
	for _, batch := range batches(urls) {
		files, err := q.artifactFiles(ctx, `
			SELECT f.bundle_id, f.url, f.type, f.debug_id, f.sourcemap, f.organization_id, f.sha256, f.size
			FROM artifact_files f
			WHERE f.bundle_id = ? AND f.type = ? AND f.url IN (`+placeholders(len(batch))+`) ORDER BY f.id`,
			append([]any{bundleID, FileSourceMap}, batch...)...)
		if err != nil {
			return nil, err
		}
		out = append(out, files...)
	}
	return out, nil
}

func (q *queries) artifactFiles(ctx context.Context, query string, args ...any) ([]ArtifactFile, error) {
	rows, err := q.query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ArtifactFile
	for rows.Next() {
		var (
			f                  ArtifactFile
			debugID, sourceMap sql.NullString
		)
		if err := rows.Scan(&f.BundleID, &f.URL, &f.Type, &debugID, &sourceMap, &f.OrganizationID, &f.SHA256, &f.Size); err != nil {
			return nil, err
		}
		f.DebugID, f.SourceMap = debugID.String, sourceMap.String
		out = append(out, f)
	}
	return out, rows.Err()
}

// TouchArtifactBundles records that bundles mapped events, which keeps them from expiring.
func (q *queries) TouchArtifactBundles(ctx context.Context, ids []int64, at time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	args := []any{db.Millis(at)}
	for _, id := range ids {
		args = append(args, id)
	}
	_, err := q.exec(ctx, `UPDATE artifact_bundles SET last_used_at = ? WHERE id IN (`+placeholders(len(ids))+`)`, args...)
	return err
}
