package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
)

type Invite struct {
	ID             int64
	OrganizationID int64
	Email          string
	Role           Role
	InvitedBy      *int64
	InvitedByName  string
	CreatedAt      time.Time
	ExpiresAt      time.Time
}

type NewInvite struct {
	OrganizationID int64
	Email          string
	Role           Role
	TokenHash      string
	InvitedBy      int64
	ExpiresAt      time.Time
}

// CreateInvite replaces any pending invite for the same email in the organization, so only the
// newest link works.
func (s *Store) CreateInvite(ctx context.Context, ni NewInvite) (Invite, error) {
	inv := Invite{
		OrganizationID: ni.OrganizationID,
		Email:          NormalizeEmail(ni.Email),
		Role:           ni.Role,
		InvitedBy:      &ni.InvitedBy,
		ExpiresAt:      db.FromMillis(db.Millis(ni.ExpiresAt)),
	}
	err := s.tx(ctx, func(q *queries) error {
		_, err := q.exec(ctx, `
			DELETE FROM invites WHERE organization_id = ? AND email = ? AND accepted_at IS NULL`,
			inv.OrganizationID, inv.Email)
		if err != nil {
			return err
		}
		now := q.nowMillis()
		inv.CreatedAt = db.FromMillis(now)
		err = q.writeRow(ctx, `
			INSERT INTO invites (organization_id, email, role, token_hash, invited_by, created_at, expires_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			RETURNING id`,
			inv.OrganizationID, inv.Email, inv.Role, ni.TokenHash, ni.InvitedBy, now, db.Millis(ni.ExpiresAt)).
			Scan(&inv.ID)
		if err != nil {
			return conflict(err)
		}
		return q.queryRow(ctx, `SELECT name FROM users WHERE id = ?`, ni.InvitedBy).Scan(&inv.InvitedByName)
	})
	if err != nil {
		return Invite{}, err
	}
	return inv, nil
}

const inviteSelect = `
	SELECT i.id, i.organization_id, i.email, i.role, i.invited_by, COALESCE(u.name, ''), i.created_at, i.expires_at
	FROM invites i LEFT JOIN users u ON u.id = i.invited_by`

func scanInvite(row interface{ Scan(...any) error }) (Invite, error) {
	var (
		inv              Invite
		invitedBy        sql.NullInt64
		created, expires int64
	)
	err := row.Scan(&inv.ID, &inv.OrganizationID, &inv.Email, &inv.Role, &invitedBy, &inv.InvitedByName,
		&created, &expires)
	if err != nil {
		return Invite{}, err
	}
	if invitedBy.Valid {
		inv.InvitedBy = &invitedBy.Int64
	}
	inv.CreatedAt, inv.ExpiresAt = db.FromMillis(created), db.FromMillis(expires)
	return inv, nil
}

// PendingInvites lists unaccepted invites, including expired ones so they can be re-sent.
func (q *queries) PendingInvites(ctx context.Context, orgID int64) ([]Invite, error) {
	rows, err := q.query(ctx, inviteSelect+`
		WHERE i.organization_id = ? AND i.accepted_at IS NULL
		ORDER BY i.created_at DESC, i.id DESC`, orgID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Invite{}
	for rows.Next() {
		inv, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

func (q *queries) DeleteInvite(ctx context.Context, orgID, inviteID int64) error {
	return affectedOne(q.exec(ctx, `
		DELETE FROM invites WHERE id = ? AND organization_id = ? AND accepted_at IS NULL`, inviteID, orgID))
}

// InviteByToken returns a usable invite: not accepted and not expired.
func (q *queries) InviteByToken(ctx context.Context, tokenHash string) (Invite, Organization, error) {
	inv, err := scanInvite(q.queryRow(ctx, inviteSelect+`
		WHERE i.token_hash = ? AND i.accepted_at IS NULL AND i.expires_at > ?`, tokenHash, q.nowMillis()))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Invite{}, Organization{}, ErrInviteInvalid
		}
		return Invite{}, Organization{}, err
	}
	var (
		o       Organization
		created int64
	)
	err = q.queryRow(ctx, `SELECT id, slug, name, created_at FROM organizations WHERE id = ?`, inv.OrganizationID).
		Scan(&o.ID, &o.Slug, &o.Name, &created)
	if err != nil {
		return Invite{}, Organization{}, err
	}
	o.CreatedAt = db.FromMillis(created)
	return inv, o, nil
}

// claimInvite marks the invite accepted. The conditional UPDATE lets only one of several
// concurrent acceptances succeed.
func (q *queries) claimInvite(ctx context.Context, tokenHash string) (Invite, Organization, error) {
	inv, o, err := q.InviteByToken(ctx, tokenHash)
	if err != nil {
		return Invite{}, Organization{}, err
	}
	now := q.nowMillis()
	res, err := q.exec(ctx, `
		UPDATE invites SET accepted_at = ?
		WHERE id = ? AND accepted_at IS NULL AND expires_at > ?`, now, inv.ID, now)
	if err := affectedOne(res, err); err != nil {
		if errors.Is(err, ErrNotFound) {
			return Invite{}, Organization{}, ErrInviteInvalid
		}
		return Invite{}, Organization{}, err
	}
	return inv, o, nil
}

// joinFromInvite adds the user with the invite's role. Someone who is already a member keeps
// their current role.
func (q *queries) joinFromInvite(ctx context.Context, inv Invite, userID int64) error {
	_, err := q.exec(ctx, `
		INSERT INTO organization_members (organization_id, user_id, role, created_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (organization_id, user_id) DO NOTHING`, inv.OrganizationID, userID, inv.Role, q.nowMillis())
	return err
}

// AcceptInvite adds an existing user to the invite's organization. The caller checks that the
// user is the one invited.
func (s *Store) AcceptInvite(ctx context.Context, tokenHash string, userID int64) (Organization, error) {
	var o Organization
	err := s.tx(ctx, func(q *queries) error {
		inv, org, err := q.claimInvite(ctx, tokenHash)
		if err != nil {
			return err
		}
		o = org
		return q.joinFromInvite(ctx, inv, userID)
	})
	return o, err
}

// AcceptInviteAsNewUser creates an account for the invited email and adds it to the organization.
func (s *Store) AcceptInviteAsNewUser(ctx context.Context, tokenHash string, nu NewUser) (User, Organization, error) {
	var (
		u User
		o Organization
	)
	err := s.tx(ctx, func(q *queries) error {
		inv, org, err := q.claimInvite(ctx, tokenHash)
		if err != nil {
			return err
		}
		nu.Email = inv.Email
		u, err = q.CreateUser(ctx, nu)
		if err != nil {
			return err
		}
		o = org
		return q.joinFromInvite(ctx, inv, u.ID)
	})
	return u, o, err
}
