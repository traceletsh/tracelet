package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/db"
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
	// OnboardingCompletedAt is when the getting-started checklist was finished or hidden. It
	// is not reset, so the checklist shows only once per organization.
	OnboardingCompletedAt *time.Time
	// RetentionDays, TraceRetentionDays and LogRetentionDays are how long events, spans and
	// logs are kept. They take priority over the server's defaults, which apply where they are nil.
	RetentionDays      *int
	TraceRetentionDays *int
	LogRetentionDays   *int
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

const MaxSlugLength = 32

// Slugify keeps lowercase ASCII letters and digits, joining the runs between them with dashes.
// It returns fallback when nothing is left, and prefixes it to slugs of only digits, which
// would look like ids.
func Slugify(name, fallback string) string {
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
		if b.Len() >= MaxSlugLength {
			break
		}
	}
	s := strings.TrimRight(b.String(), "-")
	switch {
	case s == "":
		return fallback
	case strings.Trim(s, "0123456789") == "":
		return strings.TrimRight((fallback + "-" + s)[:min(len(fallback)+1+len(s), MaxSlugLength)], "-")
	}
	return s
}

// uniqueSlug checks for a free slug up front because a failed INSERT would abort a Postgres
// transaction, leaving nothing to retry with. countQuery counts rows using the slug given as
// its last argument.
func (q *queries) uniqueSlug(ctx context.Context, base, countQuery string, args ...any) (string, error) {
	candidate := base
	// Room for the "-xxxxxx" suffix added when the base is taken.
	short := strings.TrimRight(base[:min(len(base), MaxSlugLength-7)], "-")
	for range 10 {
		var exists int
		err := q.queryRow(ctx, countQuery, append(args, candidate)...).Scan(&exists)
		if err != nil {
			return "", err
		}
		if exists == 0 {
			return candidate, nil
		}
		var b [3]byte
		_, _ = rand.Read(b[:])
		candidate = short + "-" + hex.EncodeToString(b[:])
	}
	return "", ErrConflict
}

func (q *queries) createOrganization(ctx context.Context, name string, ownerID int64) (Organization, error) {
	slug, err := q.uniqueSlug(ctx, Slugify(name, "org"), `SELECT count(*) FROM organizations WHERE slug = ?`)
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

// UpdateOrganization saves the name, slug and retention. A slug another organization uses is
// ErrConflict.
func (q *queries) UpdateOrganization(ctx context.Context, o Organization) error {
	res, err := q.exec(ctx, `
		UPDATE organizations SET name = ?, slug = ?, retention_days = ?, trace_retention_days = ?,
			log_retention_days = ?, updated_at = ?
		WHERE id = ?`,
		o.Name, o.Slug, nullInt(o.RetentionDays), nullInt(o.TraceRetentionDays), nullInt(o.LogRetentionDays),
		q.nowMillis(), o.ID)
	return affectedOne(res, conflict(err))
}

func nullInt(v *int) sql.NullInt64 {
	if v == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*v), Valid: true}
}

func intPtr(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int64)
	return &n
}

// CompleteOnboarding hides the getting-started checklist for the organization. Completing it
// again keeps the first time.
func (q *queries) CompleteOnboarding(ctx context.Context, orgID int64) error {
	return affectedOne(q.exec(ctx, `
		UPDATE organizations SET onboarding_completed_at = COALESCE(onboarding_completed_at, ?)
		WHERE id = ?`, q.nowMillis(), orgID))
}

func (q *queries) Memberships(ctx context.Context, userID int64) ([]Membership, error) {
	rows, err := q.query(ctx, `
		SELECT o.id, o.slug, o.name, o.created_at, o.onboarding_completed_at, o.retention_days, o.trace_retention_days,
			o.log_retention_days, m.role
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
			m                                    Membership
			created                              int64
			onboarding, days, traceDays, logDays sql.NullInt64
		)
		if err := rows.Scan(&m.ID, &m.Slug, &m.Name, &created, &onboarding, &days, &traceDays, &logDays, &m.Role); err != nil {
			return nil, err
		}
		m.CreatedAt, m.OnboardingCompletedAt, m.RetentionDays = db.FromMillis(created), nullMillis(onboarding), intPtr(days)
		m.TraceRetentionDays, m.LogRetentionDays = intPtr(traceDays), intPtr(logDays)
		out = append(out, m)
	}
	return out, rows.Err()
}

// Membership returns ErrNotFound both when the organization does not exist and when the user
// is not a member, so callers cannot tell the two apart.
func (q *queries) Membership(ctx context.Context, orgSlug string, userID int64) (Membership, error) {
	var (
		m                                    Membership
		created                              int64
		onboarding, days, traceDays, logDays sql.NullInt64
	)
	err := q.queryRow(ctx, `
		SELECT o.id, o.slug, o.name, o.created_at, o.onboarding_completed_at, o.retention_days, o.trace_retention_days,
			o.log_retention_days, m.role
		FROM organizations o JOIN organization_members m ON m.organization_id = o.id
		WHERE o.slug = ? AND m.user_id = ?`, orgSlug, userID).
		Scan(&m.ID, &m.Slug, &m.Name, &created, &onboarding, &days, &traceDays, &logDays, &m.Role)
	if err != nil {
		return Membership{}, notFound(err)
	}
	m.CreatedAt, m.OnboardingCompletedAt, m.RetentionDays = db.FromMillis(created), nullMillis(onboarding), intPtr(days)
	m.TraceRetentionDays, m.LogRetentionDays = intPtr(traceDays), intPtr(logDays)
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
		_, err = q.exec(ctx, `
			UPDATE issues SET assignee_id = NULL
			WHERE assignee_id = ? AND project_id IN (SELECT id FROM projects WHERE organization_id = ?)`,
			userID, orgID)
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
