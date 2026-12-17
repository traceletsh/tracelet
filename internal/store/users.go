package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
)

type User struct {
	ID           int64
	Email        string
	Name         string
	PasswordHash string
	IsSuperuser  bool
	CreatedAt    time.Time
	LastLoginAt  *time.Time
}

type NewUser struct {
	Email        string
	Name         string
	PasswordHash string
	IsSuperuser  bool
}

// NormalizeEmail is applied to every email before it is stored or looked up, so uniqueness
// is case-insensitive without dialect-specific collations.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

const userColumns = `id, email, name, password_hash, is_superuser, created_at, last_login_at`

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var (
		u         User
		created   int64
		lastLogin sql.NullInt64
	)
	err := row.Scan(&u.ID, &u.Email, &u.Name, &u.PasswordHash, &u.IsSuperuser, &created, &lastLogin)
	if err != nil {
		return User{}, err
	}
	u.CreatedAt = db.FromMillis(created)
	u.LastLoginAt = nullMillis(lastLogin)
	return u, nil
}

func (q *queries) CreateUser(ctx context.Context, nu NewUser) (User, error) {
	now := q.nowMillis()
	u, err := scanUser(q.writeRow(ctx, `
		INSERT INTO users (email, name, password_hash, is_superuser, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		RETURNING `+userColumns,
		NormalizeEmail(nu.Email), nu.Name, nu.PasswordHash, nu.IsSuperuser, now, now))
	return u, conflict(err)
}

func (q *queries) UserByID(ctx context.Context, id int64) (User, error) {
	u, err := scanUser(q.queryRow(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
	return u, notFound(err)
}

func (q *queries) UserByEmail(ctx context.Context, email string) (User, error) {
	u, err := scanUser(q.queryRow(ctx, `SELECT `+userColumns+` FROM users WHERE email = ?`,
		NormalizeEmail(email)))
	return u, notFound(err)
}

func (q *queries) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := q.queryRow(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

func (q *queries) SetPassword(ctx context.Context, userID int64, passwordHash string) error {
	return affectedOne(q.exec(ctx, `UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`,
		passwordHash, q.nowMillis(), userID))
}

func (q *queries) RecordLogin(ctx context.Context, userID int64) error {
	return affectedOne(q.exec(ctx, `UPDATE users SET last_login_at = ? WHERE id = ?`, q.nowMillis(), userID))
}

// ResetPassword sets a new password and signs the user out everywhere.
func (s *Store) ResetPassword(ctx context.Context, userID int64, passwordHash string) error {
	return s.tx(ctx, func(q *queries) error {
		if err := q.SetPassword(ctx, userID, passwordHash); err != nil {
			return err
		}
		_, err := q.exec(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
		return err
	})
}
