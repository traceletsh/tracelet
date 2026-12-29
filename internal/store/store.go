// Package store is the metadata store: users, organizations, sessions, invites and projects.
// It speaks portable SQL to SQLite or Postgres through internal/db.
package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("already exists")
	// ErrBlobUnavailable is a stored file being deleted while an upload uses it; storing it
	// again once the deletion is over works.
	ErrBlobUnavailable = errors.New("stored file is being deleted")
	ErrAlreadySetUp    = errors.New("instance is already set up")
	ErrLastOwner       = errors.New("organization must keep at least one owner")
	ErrInviteInvalid   = errors.New("invite is invalid, expired or already used")
)

type runner interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// queries holds every single-statement query. Store runs them on the read and write pools;
// inside a transaction both point at the transaction.
type queries struct {
	dialect db.Dialect
	read    runner
	write   runner
	now     func() time.Time
	// maxTagValues bounds the distinct values kept per tag key and issue.
	maxTagValues int
	// spikeCooldown is how long a spike rule stays quiet about an issue after alerting.
	spikeCooldown time.Duration
}

func (q *queries) exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return q.write.ExecContext(ctx, q.dialect.Rebind(query), args...)
}

func (q *queries) queryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return q.read.QueryRowContext(ctx, q.dialect.Rebind(query), args...)
}

func (q *queries) query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return q.read.QueryContext(ctx, q.dialect.Rebind(query), args...)
}

// writeRow is for INSERT/UPDATE ... RETURNING, which must go to the write pool.
func (q *queries) writeRow(ctx context.Context, query string, args ...any) *sql.Row {
	return q.write.QueryRowContext(ctx, q.dialect.Rebind(query), args...)
}

// writeQuery is for statements that write and return several rows; read them to the end.
func (q *queries) writeQuery(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return q.write.QueryContext(ctx, q.dialect.Rebind(query), args...)
}

func (q *queries) nowMillis() int64 { return db.Millis(q.now()) }

type Store struct {
	*queries
	db *db.DB
}

// DefaultMaxTagValues is how many distinct values of one tag an issue keeps unless set
// otherwise.
const DefaultMaxTagValues = 1000

func New(d *db.DB) *Store {
	return &Store{db: d, queries: &queries{
		dialect: d.Dialect, read: d.Read, write: d.Write, now: time.Now, maxTagValues: DefaultMaxTagValues,
		spikeCooldown: DefaultSpikeCooldown,
	}}
}

// SetMaxTagValues bounds the distinct values each issue keeps per tag key; a negative n means
// no bound. Values past the bound, typically of tags unique to each event such as a request
// id, are not indexed; their events are still stored.
func (s *Store) SetMaxTagValues(n int) { s.maxTagValues = n }

// DefaultSpikeCooldown is how long a spike rule stays quiet about an issue unless set otherwise.
const DefaultSpikeCooldown = time.Hour

func (s *Store) SetSpikeCooldown(d time.Duration) { s.spikeCooldown = d }

// SetClock replaces the store's clock; for tests.
func (s *Store) SetClock(now func() time.Time) { s.now = now }

func (s *Store) tx(ctx context.Context, fn func(q *queries) error) error {
	tx, err := s.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(&queries{dialect: s.dialect, read: tx, write: tx, now: s.now, maxTagValues: s.maxTagValues, spikeCooldown: s.spikeCooldown}); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func conflict(err error) error {
	if db.IsUniqueViolation(err) {
		return ErrConflict
	}
	return err
}

func affectedOne(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func nullMillis(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := db.FromMillis(v.Int64)
	return &t
}
