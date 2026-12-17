package store

import (
	"context"
	"strconv"
)

// DefaultOrganizationName names the organization created for a new account. Users can rename
// it or create more organizations later.
const DefaultOrganizationName = "Default"

const setupCompletedKey = "setup_completed_at"

func (q *queries) NeedsSetup(ctx context.Context) (bool, error) {
	var n int
	err := q.queryRow(ctx, `SELECT count(*) FROM settings WHERE key = ?`, setupCompletedKey).Scan(&n)
	return n == 0, err
}

// Setup creates the first user and their default organization. Claiming the setup marker with
// ON CONFLICT DO NOTHING makes concurrent attempts safe on both dialects: exactly one inserts it.
func (s *Store) Setup(ctx context.Context, nu NewUser) (User, Organization, error) {
	var (
		u User
		o Organization
	)
	err := s.tx(ctx, func(q *queries) error {
		now := q.nowMillis()
		res, err := q.exec(ctx, `
			INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
			ON CONFLICT (key) DO NOTHING`, setupCompletedKey, strconv.FormatInt(now, 10), now)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrAlreadySetUp
		}
		if n, err := q.CountUsers(ctx); err != nil {
			return err
		} else if n > 0 {
			return ErrAlreadySetUp
		}
		u, o, err = q.createUserWithOrganization(ctx, nu)
		return err
	})
	return u, o, err
}

// SignUp creates a user and their default organization, for instances with open sign-up.
func (s *Store) SignUp(ctx context.Context, nu NewUser) (User, Organization, error) {
	var (
		u User
		o Organization
	)
	err := s.tx(ctx, func(q *queries) error {
		var err error
		u, o, err = q.createUserWithOrganization(ctx, nu)
		return err
	})
	return u, o, err
}

func (q *queries) createUserWithOrganization(ctx context.Context, nu NewUser) (User, Organization, error) {
	u, err := q.CreateUser(ctx, nu)
	if err != nil {
		return User{}, Organization{}, err
	}
	o, err := q.createOrganization(ctx, DefaultOrganizationName, u.ID)
	if err != nil {
		return User{}, Organization{}, err
	}
	return u, o, nil
}
