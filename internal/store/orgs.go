package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
)

type Role string

const (
	RoleOwner  Role = "owner"
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

func (r Role) Valid() bool {
	return r == RoleOwner || r == RoleAdmin || r == RoleMember
}

type Organization struct {
	ID        int64
	Slug      string
	Name      string
	CreatedAt time.Time
}

// Membership is an organization seen from one of its members.
type Membership struct {
	Organization
	Role Role
}

// Member is a user seen from an organization.
type Member struct {
	UserID   int64
	Email    string
	Name     string
	Role     Role
	JoinedAt time.Time
}

const maxSlugLen = 40

// Slugify keeps lowercase ASCII letters and digits, joining the runs between them with dashes.
func Slugify(name string) string {
	var b strings.Builder
	dash := false
	for _, c := range strings.ToLower(name) {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(c)
		default:
			dash = true
		}
		if b.Len() >= maxSlugLen {
			break
		}
	}
	s := strings.TrimRight(b.String(), "-")
	if s == "" {
		return "org"
	}
	return s
}

// uniqueSlug checks for a free slug up front because a failed INSERT would abort a Postgres
// transaction, leaving nothing to retry with.
func (q *queries) uniqueSlug(ctx context.Context, name string) (string, error) {
	base := Slugify(name)
	candidate := base
	for range 10 {
		var exists int
		err := q.queryRow(ctx, `SELECT count(*) FROM organizations WHERE slug = ?`, candidate).Scan(&exists)
		if err != nil {
			return "", err
		}
		if exists == 0 {
			return candidate, nil
		}
		var b [3]byte
		_, _ = rand.Read(b[:])
		candidate = base + "-" + hex.EncodeToString(b[:])
	}
	return "", ErrConflict
}

func (q *queries) createOrganization(ctx context.Context, name string, ownerID int64) (Organization, error) {
	slug, err := q.uniqueSlug(ctx, name)
	if err != nil {
		return Organization{}, err
	}
	now := q.nowMillis()
	o := Organization{Slug: slug, Name: name, CreatedAt: db.FromMillis(now)}
	err = q.writeRow(ctx, `
		INSERT INTO organizations (slug, name, created_at, updated_at) VALUES (?, ?, ?, ?)
		RETURNING id`, slug, name, now, now).Scan(&o.ID)
	if err != nil {
		return Organization{}, conflict(err)
	}
	if err := q.AddMember(ctx, o.ID, ownerID, RoleOwner); err != nil {
		return Organization{}, err
	}
	return o, nil
}

// CreateOrganization creates an organization with a slug derived from its name and makes
// ownerID its owner.
func (s *Store) CreateOrganization(ctx context.Context, name string, ownerID int64) (Organization, error) {
	var o Organization
	err := s.tx(ctx, func(q *queries) error {
		var err error
		o, err = q.createOrganization(ctx, name, ownerID)
		return err
	})
	return o, err
}

func (q *queries) RenameOrganization(ctx context.Context, orgID int64, name string) error {
	return affectedOne(q.exec(ctx, `UPDATE organizations SET name = ?, updated_at = ? WHERE id = ?`,
		name, q.nowMillis(), orgID))
}

func (q *queries) Memberships(ctx context.Context, userID int64) ([]Membership, error) {
	rows, err := q.query(ctx, `
		SELECT o.id, o.slug, o.name, o.created_at, m.role
		FROM organization_members m JOIN organizations o ON o.id = m.organization_id
		WHERE m.user_id = ?
		ORDER BY lower(o.name), o.id`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Membership{}
	for rows.Next() {
		var (
			m       Membership
			created int64
		)
		if err := rows.Scan(&m.ID, &m.Slug, &m.Name, &created, &m.Role); err != nil {
			return nil, err
		}
		m.CreatedAt = db.FromMillis(created)
		out = append(out, m)
	}
	return out, rows.Err()
}

// Membership returns ErrNotFound both when the organization does not exist and when the user
// is not a member, so callers cannot tell the two apart.
func (q *queries) Membership(ctx context.Context, orgSlug string, userID int64) (Membership, error) {
	var (
		m       Membership
		created int64
	)
	err := q.queryRow(ctx, `
		SELECT o.id, o.slug, o.name, o.created_at, m.role
		FROM organizations o JOIN organization_members m ON m.organization_id = o.id
		WHERE o.slug = ? AND m.user_id = ?`, orgSlug, userID).
		Scan(&m.ID, &m.Slug, &m.Name, &created, &m.Role)
	if err != nil {
		return Membership{}, notFound(err)
	}
	m.CreatedAt = db.FromMillis(created)
	return m, nil
}

func (q *queries) Members(ctx context.Context, orgID int64) ([]Member, error) {
	rows, err := q.query(ctx, `
		SELECT u.id, u.email, u.name, m.role, m.created_at
		FROM organization_members m JOIN users u ON u.id = m.user_id
		WHERE m.organization_id = ?
		ORDER BY lower(u.name), u.id`, orgID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Member{}
	for rows.Next() {
		var (
			m      Member
			joined int64
		)
		if err := rows.Scan(&m.UserID, &m.Email, &m.Name, &m.Role, &joined); err != nil {
			return nil, err
		}
		m.JoinedAt = db.FromMillis(joined)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (q *queries) Member(ctx context.Context, orgID, userID int64) (Member, error) {
	var (
		m      Member
		joined int64
	)
	err := q.queryRow(ctx, `
		SELECT u.id, u.email, u.name, m.role, m.created_at
		FROM organization_members m JOIN users u ON u.id = m.user_id
		WHERE m.organization_id = ? AND m.user_id = ?`, orgID, userID).
		Scan(&m.UserID, &m.Email, &m.Name, &m.Role, &joined)
	if err != nil {
		return Member{}, notFound(err)
	}
	m.JoinedAt = db.FromMillis(joined)
	return m, nil
}

func (q *queries) AddMember(ctx context.Context, orgID, userID int64, role Role) error {
	_, err := q.exec(ctx, `
		INSERT INTO organization_members (organization_id, user_id, role, created_at)
		VALUES (?, ?, ?, ?)`, orgID, userID, role, q.nowMillis())
	return conflict(err)
}

// lockOrganization serializes owner-count checks: touching the organization row takes a row
// lock on Postgres, and SQLite transactions already hold the database write lock.
func (q *queries) lockOrganization(ctx context.Context, orgID int64) error {
	return affectedOne(q.exec(ctx, `UPDATE organizations SET updated_at = ? WHERE id = ?`,
		q.nowMillis(), orgID))
}

func (q *queries) ensureAnotherOwner(ctx context.Context, orgID, userID int64) error {
	var others int
	err := q.queryRow(ctx, `
		SELECT count(*) FROM organization_members
		WHERE organization_id = ? AND role = ? AND user_id <> ?`, orgID, RoleOwner, userID).Scan(&others)
	if err != nil {
		return err
	}
	if others == 0 {
		return ErrLastOwner
	}
	return nil
}

func (s *Store) SetMemberRole(ctx context.Context, orgID, userID int64, role Role) error {
	return s.tx(ctx, func(q *queries) error {
		if err := q.lockOrganization(ctx, orgID); err != nil {
			return err
		}
		current, err := q.Member(ctx, orgID, userID)
		if err != nil {
			return err
		}
		if current.Role == RoleOwner && role != RoleOwner {
			if err := q.ensureAnotherOwner(ctx, orgID, userID); err != nil {
				return err
			}
		}
		_, err = q.exec(ctx, `UPDATE organization_members SET role = ? WHERE organization_id = ? AND user_id = ?`,
			role, orgID, userID)
		if err != nil {
			return err
		}
		return q.deleteUngrantableInvites(ctx, orgID, userID, role)
	})
}

func (s *Store) RemoveMember(ctx context.Context, orgID, userID int64) error {
	return s.tx(ctx, func(q *queries) error {
		if err := q.lockOrganization(ctx, orgID); err != nil {
			return err
		}
		current, err := q.Member(ctx, orgID, userID)
		if err != nil {
			return err
		}
		if current.Role == RoleOwner {
			if err := q.ensureAnotherOwner(ctx, orgID, userID); err != nil {
				return err
			}
		}
		_, err = q.exec(ctx, `DELETE FROM organization_members WHERE organization_id = ? AND user_id = ?`,
			orgID, userID)
		if err != nil {
			return err
		}
		return q.deleteUngrantableInvites(ctx, orgID, userID, "")
	})
}

// deleteUngrantableInvites revokes pending invites a user created but could no longer create
// with their new role (empty when they left), so a demoted or removed admin's links stop
// granting access. Owners may invite any role, admins anything but owner, members nothing.
func (q *queries) deleteUngrantableInvites(ctx context.Context, orgID, userID int64, role Role) error {
	var err error
	switch role {
	case RoleOwner:
		return nil
	case RoleAdmin:
		_, err = q.exec(ctx, `
			DELETE FROM invites
			WHERE organization_id = ? AND invited_by = ? AND accepted_at IS NULL AND role = ?`,
			orgID, userID, RoleOwner)
	default:
		_, err = q.exec(ctx, `
			DELETE FROM invites WHERE organization_id = ? AND invited_by = ? AND accepted_at IS NULL`,
			orgID, userID)
	}
	return err
}
