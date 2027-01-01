package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"time"

	"github.com/traceletsh/tracelet/internal/db"
)

type Project struct {
	ID             int64
	OrganizationID int64
	Slug           string
	Name           string
	Platform       string
	// ScrubData takes secrets out of what the project's apps send before it is stored.
	ScrubData bool
	CreatedAt time.Time
	// ReceivedEvents counts error events accepted for processing; FirstEventAt and LastEventAt
	// are nil until the first one arrives.
	ReceivedEvents int64
	FirstEventAt   *time.Time
	LastEventAt    *time.Time
}

// ProjectKey is a client key. Its public key goes into the DSN that SDKs send events with.
type ProjectKey struct {
	ID        int64
	ProjectID int64
	Label     string
	PublicKey string
	Active    bool
	RateLimit *RateLimit
	// SpanRateLimit and LogRateLimit are the key's own; nil leaves them to the server's defaults.
	SpanRateLimit *RateLimit
	LogRateLimit  *RateLimit
	CreatedAt     time.Time
}

// RateLimit caps how many events a client key may send per window; nil means unlimited.
type RateLimit struct {
	Count  int
	Window time.Duration
}

func (r *RateLimit) columns() (count, windowSeconds sql.NullInt64) {
	if r == nil {
		return count, windowSeconds
	}
	return sql.NullInt64{Int64: int64(r.Count), Valid: true},
		sql.NullInt64{Int64: int64(r.Window / time.Second), Valid: true}
}

func rateLimitFrom(count, windowSeconds sql.NullInt64) *RateLimit {
	if !count.Valid || !windowSeconds.Valid {
		return nil
	}
	return &RateLimit{Count: int(count.Int64), Window: time.Duration(windowSeconds.Int64) * time.Second}
}

// rateLimitSelect reads a key's three rate limits into rateLimitColumns.
const rateLimitSelect = `rate_limit_count, rate_limit_window_seconds, span_rate_limit_count,
	span_rate_limit_window_seconds, log_rate_limit_count, log_rate_limit_window_seconds`

type rateLimitColumns [6]sql.NullInt64

func (c *rateLimitColumns) dest() []any {
	out := make([]any, len(c))
	for i := range c {
		out[i] = &c[i]
	}
	return out
}

func (c *rateLimitColumns) limits() (errors, spans, logs *RateLimit) {
	return rateLimitFrom(c[0], c[1]), rateLimitFrom(c[2], c[3]), rateLimitFrom(c[4], c[5])
}

const DefaultProjectKeyLabel = "Default"

// CreateProject creates a project with a slug unique in its organization and a first client key.
func (s *Store) CreateProject(ctx context.Context, orgID int64, name, platform string) (Project, error) {
	p := Project{OrganizationID: orgID, Name: name, Platform: platform}
	err := s.tx(ctx, func(q *queries) error {
		slug, err := q.uniqueSlug(ctx, Slugify(name, "project"),
			`SELECT count(*) FROM projects WHERE organization_id = ? AND slug = ?`, orgID)
		if err != nil {
			return err
		}
		now := q.nowMillis()
		p.Slug, p.CreatedAt = slug, db.FromMillis(now)
		err = q.writeRow(ctx, `
			INSERT INTO projects (organization_id, slug, name, platform, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)
			RETURNING id, scrub_data`, orgID, slug, name, platform, now, now).Scan(&p.ID, &p.ScrubData)
		if err != nil {
			return conflict(err)
		}
		_, err = q.CreateProjectKey(ctx, p.ID, DefaultProjectKeyLabel)
		return err
	})
	if err != nil {
		return Project{}, err
	}
	return p, nil
}

const projectSelect = `
	SELECT id, organization_id, slug, name, platform, scrub_data, created_at, received_events, first_event_at,
		last_event_at
	FROM projects`

func scanProject(row interface{ Scan(...any) error }) (Project, error) {
	var (
		p           Project
		created     int64
		first, last sql.NullInt64
	)
	if err := row.Scan(&p.ID, &p.OrganizationID, &p.Slug, &p.Name, &p.Platform, &p.ScrubData, &created,
		&p.ReceivedEvents, &first, &last); err != nil {
		return Project{}, err
	}
	p.CreatedAt = db.FromMillis(created)
	p.FirstEventAt, p.LastEventAt = nullMillis(first), nullMillis(last)
	return p, nil
}

func (q *queries) Projects(ctx context.Context, orgID int64) ([]Project, error) {
	rows, err := q.query(ctx, projectSelect+` WHERE organization_id = ? ORDER BY lower(name), id`, orgID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (q *queries) ProjectBySlug(ctx context.Context, orgID int64, slug string) (Project, error) {
	p, err := scanProject(q.queryRow(ctx, projectSelect+` WHERE organization_id = ? AND slug = ?`, orgID, slug))
	if err != nil {
		return Project{}, notFound(err)
	}
	return p, nil
}

func (q *queries) ProjectByID(ctx context.Context, id int64) (Project, error) {
	p, err := scanProject(q.queryRow(ctx, projectSelect+` WHERE id = ?`, id))
	return p, notFound(err)
}

// UpdateProject changes the name, slug and platform. DSNs use the project id, so they keep
// working when the slug changes. A slug another project in the organization uses is ErrConflict.
func (q *queries) UpdateProject(ctx context.Context, projectID int64, name, slug, platform string) error {
	res, err := q.exec(ctx, `UPDATE projects SET name = ?, slug = ?, platform = ?, updated_at = ? WHERE id = ?`,
		name, slug, platform, q.nowMillis(), projectID)
	return affectedOne(res, conflict(err))
}

func (q *queries) SetProjectScrubbing(ctx context.Context, projectID int64, on bool) error {
	return affectedOne(q.exec(ctx, `UPDATE projects SET scrub_data = ?, updated_at = ? WHERE id = ?`, on, q.nowMillis(), projectID))
}

// ProjectsScrubbing tells, of the given projects, which scrub what their apps send. Projects
// that no longer exist are left out.
func (q *queries) ProjectsScrubbing(ctx context.Context, projectIDs []int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	if len(projectIDs) == 0 {
		return out, nil
	}
	args := make([]any, len(projectIDs))
	for i, id := range projectIDs {
		args[i] = id
	}
	rows, err := q.query(ctx, `SELECT id, scrub_data FROM projects WHERE id IN (`+placeholders(len(args))+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			id int64
			on bool
		)
		if err := rows.Scan(&id, &on); err != nil {
			return nil, err
		}
		out[id] = on
	}
	return out, rows.Err()
}

// DeleteProject removes the project and, through cascading foreign keys, its client keys.
func (q *queries) DeleteProject(ctx context.Context, projectID int64) error {
	return affectedOne(q.exec(ctx, `DELETE FROM projects WHERE id = ?`, projectID))
}

func newPublicKey() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (q *queries) CreateProjectKey(ctx context.Context, projectID int64, label string) (ProjectKey, error) {
	now := q.nowMillis()
	k := ProjectKey{ProjectID: projectID, Label: label, PublicKey: newPublicKey(), Active: true, CreatedAt: db.FromMillis(now)}
	err := q.writeRow(ctx, `
		INSERT INTO project_keys (project_id, public_key, label, is_active, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		RETURNING id`, projectID, k.PublicKey, label, true, now, now).Scan(&k.ID)
	if err != nil {
		return ProjectKey{}, conflict(err)
	}
	return k, nil
}

const projectKeySelect = `
	SELECT id, project_id, label, public_key, is_active, created_at, ` + rateLimitSelect + `
	FROM project_keys`

func scanProjectKey(row interface{ Scan(...any) error }) (ProjectKey, error) {
	var (
		k       ProjectKey
		limits  rateLimitColumns
		created int64
	)
	if err := row.Scan(append([]any{&k.ID, &k.ProjectID, &k.Label, &k.PublicKey, &k.Active, &created}, limits.dest()...)...); err != nil {
		return ProjectKey{}, err
	}
	k.RateLimit, k.SpanRateLimit, k.LogRateLimit = limits.limits()
	k.CreatedAt = db.FromMillis(created)
	return k, nil
}

func (q *queries) ProjectKeys(ctx context.Context, projectID int64) ([]ProjectKey, error) {
	rows, err := q.query(ctx, projectKeySelect+` WHERE project_id = ? ORDER BY created_at, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []ProjectKey{}
	for rows.Next() {
		k, err := scanProjectKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (q *queries) ProjectKey(ctx context.Context, projectID, keyID int64) (ProjectKey, error) {
	k, err := scanProjectKey(q.queryRow(ctx, projectKeySelect+` WHERE project_id = ? AND id = ?`, projectID, keyID))
	if err != nil {
		return ProjectKey{}, notFound(err)
	}
	return k, nil
}

// UpdateProjectKey saves a key's label, active flag and rate limits. The public key itself never
// changes, so a DSN stays valid for as long as its key exists.
func (q *queries) UpdateProjectKey(ctx context.Context, k ProjectKey) error {
	count, window := k.RateLimit.columns()
	spanCount, spanWindow := k.SpanRateLimit.columns()
	logCount, logWindow := k.LogRateLimit.columns()
	return affectedOne(q.exec(ctx, `
		UPDATE project_keys
		SET label = ?, is_active = ?, rate_limit_count = ?, rate_limit_window_seconds = ?,
			span_rate_limit_count = ?, span_rate_limit_window_seconds = ?,
			log_rate_limit_count = ?, log_rate_limit_window_seconds = ?, updated_at = ?
		WHERE project_id = ? AND id = ?`,
		k.Label, k.Active, count, window, spanCount, spanWindow, logCount, logWindow, q.nowMillis(), k.ProjectID, k.ID))
}

func (q *queries) DeleteProjectKey(ctx context.Context, projectID, keyID int64) error {
	return affectedOne(q.exec(ctx, `DELETE FROM project_keys WHERE project_id = ? AND id = ?`, projectID, keyID))
}

// ProjectActivity is how much a project sent over a period.
type ProjectActivity struct {
	Errors int64
	Traces int64
	Logs   int64
}

// ProjectsActivity counts each project's errors, traces and logs from since on, the way the
// issue, trace and log lists count them. Projects that sent nothing are left out.
func (s *Store) ProjectsActivity(ctx context.Context, projectIDs []int64, since time.Time) (map[int64]ProjectActivity, error) {
	out := map[int64]ProjectActivity{}
	if len(projectIDs) == 0 {
		return out, nil
	}
	in := placeholders(len(projectIDs))
	for _, c := range []struct {
		query string
		since int64
		field func(*ProjectActivity) *int64
	}{
		{`SELECT project_id, count(*) FROM events WHERE project_id IN (` + in + `) AND received_at >= ? GROUP BY project_id`,
			db.Millis(since), func(a *ProjectActivity) *int64 { return &a.Errors }},
		{`SELECT project_id, count(*) FROM spans WHERE is_segment AND project_id IN (` + in + `) AND start_ns >= ? GROUP BY project_id`,
			since.UnixNano(), func(a *ProjectActivity) *int64 { return &a.Traces }},
		{`SELECT project_id, count(*) FROM logs WHERE project_id IN (` + in + `) AND time_ns >= ? GROUP BY project_id`,
			since.UnixNano(), func(a *ProjectActivity) *int64 { return &a.Logs }},
	} {
		args := make([]any, 0, len(projectIDs)+1)
		for _, id := range projectIDs {
			args = append(args, id)
		}
		if err := s.countByProject(ctx, c.query, append(args, c.since), func(id, n int64) {
			a := out[id]
			*c.field(&a) = n
			out[id] = a
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) countByProject(ctx context.Context, query string, args []any, add func(id, n int64)) error {
	rows, err := s.query(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, n int64
		if err := rows.Scan(&id, &n); err != nil {
			return err
		}
		add(id, n)
	}
	return rows.Err()
}
