package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
)

type Project struct {
	ID             int64
	OrganizationID int64
	Slug           string
	Name           string
	Platform       string
	CreatedAt      time.Time
}

// ProjectKey is a client key. Its public key goes into the DSN that SDKs send events with.
type ProjectKey struct {
	ID        int64
	ProjectID int64
	Label     string
	PublicKey string
	Active    bool
	CreatedAt time.Time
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
			RETURNING id`, orgID, slug, name, platform, now, now).Scan(&p.ID)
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

const projectSelect = `SELECT id, organization_id, slug, name, platform, created_at FROM projects`

func scanProject(row interface{ Scan(...any) error }) (Project, error) {
	var (
		p       Project
		created int64
	)
	if err := row.Scan(&p.ID, &p.OrganizationID, &p.Slug, &p.Name, &p.Platform, &created); err != nil {
		return Project{}, err
	}
	p.CreatedAt = db.FromMillis(created)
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

// UpdateProject changes the name, slug and platform. DSNs use the project id, so they keep
// working when the slug changes. A slug another project in the organization uses is ErrConflict.
func (q *queries) UpdateProject(ctx context.Context, projectID int64, name, slug, platform string) error {
	res, err := q.exec(ctx, `UPDATE projects SET name = ?, slug = ?, platform = ?, updated_at = ? WHERE id = ?`,
		name, slug, platform, q.nowMillis(), projectID)
	return affectedOne(res, conflict(err))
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

const projectKeySelect = `SELECT id, project_id, label, public_key, is_active, created_at FROM project_keys`

func scanProjectKey(row interface{ Scan(...any) error }) (ProjectKey, error) {
	var (
		k       ProjectKey
		created int64
	)
	if err := row.Scan(&k.ID, &k.ProjectID, &k.Label, &k.PublicKey, &k.Active, &created); err != nil {
		return ProjectKey{}, err
	}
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

// UpdateProjectKey renames a key or turns it off and on. The public key itself never changes,
// so a DSN stays valid for as long as its key exists.
func (q *queries) UpdateProjectKey(ctx context.Context, projectID, keyID int64, label string, active bool) error {
	return affectedOne(q.exec(ctx, `
		UPDATE project_keys SET label = ?, is_active = ?, updated_at = ? WHERE project_id = ? AND id = ?`,
		label, active, q.nowMillis(), projectID, keyID))
}

func (q *queries) DeleteProjectKey(ctx context.Context, projectID, keyID int64) error {
	return affectedOne(q.exec(ctx, `DELETE FROM project_keys WHERE project_id = ? AND id = ?`, projectID, keyID))
}
