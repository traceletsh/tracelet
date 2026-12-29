package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
)

// BuildRelease is a release as builds see it, across the projects of one organization that
// have it.
type BuildRelease struct {
	Version string
	// CreatedAt is when a build created the release, or when its first event came in.
	CreatedAt  time.Time
	ReleasedAt *time.Time
	Projects   []ReleaseProject
}

type ReleaseProject struct {
	ID   int64
	Slug string
	Name string
}

type Deploy struct {
	ID          int64
	Environment string
	Name        string
	URL         string
	StartedAt   *time.Time
	FinishedAt  time.Time
}

// CreateRelease records a release a build is about to ship for projects. A release already
// seen in events keeps when it was first seen, so issues fixed in it stay fixed.
func (q *queries) CreateRelease(ctx context.Context, projectIDs []int64, version string) error {
	now := q.nowMillis()
	for _, p := range projectIDs {
		_, err := q.exec(ctx, `
			INSERT INTO releases (project_id, version, first_seen_at, last_seen_at, created_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (project_id, version) DO UPDATE SET
				created_at = COALESCE(releases.created_at, excluded.created_at)`, p, version, now, now, now)
		if err != nil {
			return err
		}
	}
	return nil
}

// releaseScope selects the releases of a version in the organization, of projectIDs only when
// given.
func releaseScope(orgID int64, projectIDs []int64, version string) (string, []any) {
	where, args := projectScope(orgID, projectIDs)
	return where + ` AND r.version = ?`, append(args, version)
}

// FinalizeRelease records when a release shipped. It returns ErrNotFound when no project in
// scope has the release.
func (q *queries) FinalizeRelease(ctx context.Context, orgID int64, projectIDs []int64, version string, at time.Time) error {
	where, args := releaseScope(orgID, projectIDs, version)
	return affectedOne(q.exec(ctx, `
		UPDATE releases SET released_at = ?
		WHERE id IN (SELECT r.id FROM releases r JOIN projects p ON p.id = r.project_id WHERE `+where+`)`,
		append([]any{db.Millis(at)}, args...)...))
}

// BuildRelease returns ErrNotFound when no project in scope has the release.
func (q *queries) BuildRelease(ctx context.Context, orgID int64, projectIDs []int64, version string) (BuildRelease, error) {
	where, args := releaseScope(orgID, projectIDs, version)
	rows, err := q.query(ctx, `
		SELECT p.id, p.slug, p.name, COALESCE(r.created_at, r.first_seen_at), r.released_at
		FROM releases r JOIN projects p ON p.id = r.project_id
		WHERE `+where+` ORDER BY p.slug`, args...)
	if err != nil {
		return BuildRelease{}, err
	}
	defer func() { _ = rows.Close() }()
	out := BuildRelease{Version: version}
	var created int64
	for rows.Next() {
		var (
			p        ReleaseProject
			at       int64
			released sql.NullInt64
		)
		if err := rows.Scan(&p.ID, &p.Slug, &p.Name, &at, &released); err != nil {
			return BuildRelease{}, err
		}
		if created == 0 || at < created {
			created = at
		}
		if r := nullMillis(released); r != nil && (out.ReleasedAt == nil || r.After(*out.ReleasedAt)) {
			out.ReleasedAt = r
		}
		out.Projects = append(out.Projects, p)
	}
	if err := rows.Err(); err != nil {
		return BuildRelease{}, err
	}
	if len(out.Projects) == 0 {
		return BuildRelease{}, ErrNotFound
	}
	out.CreatedAt = db.FromMillis(created)
	return out, nil
}

// CreateDeploy records a deploy of a release, for each project in scope that has it. It
// returns ErrNotFound when none does.
func (s *Store) CreateDeploy(ctx context.Context, orgID int64, projectIDs []int64, version string, d Deploy) (Deploy, error) {
	var out Deploy
	err := s.tx(ctx, func(q *queries) error {
		var err error
		out, err = q.createDeploy(ctx, orgID, projectIDs, version, d)
		return err
	})
	return out, err
}

func (q *queries) createDeploy(ctx context.Context, orgID int64, projectIDs []int64, version string, d Deploy) (Deploy, error) {
	where, args := releaseScope(orgID, projectIDs, version)
	var started sql.NullInt64
	if d.StartedAt != nil {
		started = sql.NullInt64{Int64: db.Millis(*d.StartedAt), Valid: true}
	}
	now := q.nowMillis()
	var first int64
	rows, err := q.query(ctx, `SELECT r.id FROM releases r JOIN projects p ON p.id = r.project_id WHERE `+where, args...)
	if err != nil {
		return Deploy{}, err
	}
	var releases []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return Deploy{}, err
		}
		releases = append(releases, id)
	}
	if err := rows.Close(); err != nil {
		return Deploy{}, err
	}
	if len(releases) == 0 {
		return Deploy{}, ErrNotFound
	}
	for _, r := range releases {
		var id int64
		err := q.writeRow(ctx, `
			INSERT INTO deploys (release_id, environment, name, url, started_at, finished_at, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			RETURNING id`, r, d.Environment, nullString(d.Name), nullString(d.URL), started, db.Millis(d.FinishedAt), now).Scan(&id)
		if err != nil {
			return Deploy{}, err
		}
		if first == 0 {
			first = id
		}
	}
	d.ID = first
	return d, nil
}
