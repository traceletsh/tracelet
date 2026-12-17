package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
)

// Session.ID is the hash of the token in the browser's cookie; the token itself is never stored.
type Session struct {
	ID         string
	UserID     int64
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
	IP         string
	UserAgent  string
}

func (q *queries) CreateSession(ctx context.Context, s Session) error {
	_, err := q.exec(ctx, `
		INSERT INTO sessions (id, user_id, created_at, last_seen_at, expires_at, ip, user_agent)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.UserID, db.Millis(s.CreatedAt), db.Millis(s.LastSeenAt), db.Millis(s.ExpiresAt),
		s.IP, s.UserAgent)
	return err
}

// SessionUser returns the session and its user without checking expiry.
func (q *queries) SessionUser(ctx context.Context, id string) (Session, User, error) {
	var (
		s                      Session
		u                      User
		created, seen, expires int64
		userCreated            int64
		lastLogin              sql.NullInt64
	)
	err := q.queryRow(ctx, `
		SELECT s.id, s.user_id, s.created_at, s.last_seen_at, s.expires_at, s.ip, s.user_agent,
		       u.id, u.email, u.name, u.password_hash, u.is_superuser, u.created_at, u.last_login_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id = ?`, id).
		Scan(&s.ID, &s.UserID, &created, &seen, &expires, &s.IP, &s.UserAgent,
			&u.ID, &u.Email, &u.Name, &u.PasswordHash, &u.IsSuperuser, &userCreated, &lastLogin)
	if err != nil {
		return Session{}, User{}, notFound(err)
	}
	s.CreatedAt, s.LastSeenAt, s.ExpiresAt = db.FromMillis(created), db.FromMillis(seen), db.FromMillis(expires)
	u.CreatedAt = db.FromMillis(userCreated)
	u.LastLoginAt = nullMillis(lastLogin)
	return s, u, nil
}

func (q *queries) TouchSession(ctx context.Context, id string, lastSeen, expires time.Time) error {
	return affectedOne(q.exec(ctx, `UPDATE sessions SET last_seen_at = ?, expires_at = ? WHERE id = ?`,
		db.Millis(lastSeen), db.Millis(expires), id))
}

func (q *queries) DeleteSession(ctx context.Context, id string) error {
	_, err := q.exec(ctx, `DELETE FROM sessions WHERE id = ?`, id)
	return err
}

func (q *queries) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	res, err := q.exec(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, q.nowMillis())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
