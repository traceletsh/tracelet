package store

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
)

// ClaimedEvent is a queued item reserved by one worker until its lease ends.
type ClaimedEvent struct {
	ID         int64
	ProjectID  int64
	Kind       string
	EventID    string
	Payload    []byte
	ReceivedAt time.Time
	// Attempts counts this claim too.
	Attempts int
}

// ClaimEvents reserves up to limit items of one kind that are ready, oldest first, by moving
// their available_at past the lease. Items of a worker that dies become ready again when the
// lease ends. Concurrent workers on Postgres skip each other's rows instead of waiting.
func (s *Store) ClaimEvents(ctx context.Context, kind, owner string, limit int, lease time.Duration) ([]ClaimedEvent, error) {
	now := s.now()
	query := `
		UPDATE ingest_queue SET available_at = ?, claimed_by = ?, attempts = attempts + 1
		WHERE id IN (
			SELECT id FROM ingest_queue WHERE kind = ? AND available_at <= ?
			ORDER BY available_at, id LIMIT ?` + s.skipLocked() + `
		)
		RETURNING id, project_id, kind, event_id, payload, received_at, attempts`
	rows, err := s.db.Write.QueryContext(ctx, s.dialect.Rebind(query),
		db.Millis(now.Add(lease)), owner, kind, db.Millis(now), limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ClaimedEvent
	for rows.Next() {
		var (
			c        ClaimedEvent
			received int64
		)
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.Kind, &c.EventID, &c.Payload, &received, &c.Attempts); err != nil {
			return nil, err
		}
		c.ReceivedAt = db.FromMillis(received)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b ClaimedEvent) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

func (s *Store) skipLocked() string {
	if s.dialect == db.Postgres {
		return ` FOR UPDATE SKIP LOCKED`
	}
	// SQLite has one writer at a time, so no two claims can overlap.
	return ""
}

// RetryEvent releases a claimed item to be tried again at retryAt.
func (s *Store) RetryEvent(ctx context.Context, id int64, retryAt time.Time, reason string) error {
	_, err := s.exec(ctx, `
		UPDATE ingest_queue SET available_at = ?, claimed_by = NULL, last_error = ? WHERE id = ?`,
		db.Millis(retryAt), reason, id)
	return err
}

// PostponeEvents releases claimed items to be tried again at retryAt without counting the
// attempt, for work that failed because the database was unavailable rather than because of
// the items.
func (s *Store) PostponeEvents(ctx context.Context, ids []int64, retryAt time.Time, reason string) error {
	args := make([]any, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
	}
	for chunk := range slices.Chunk(args, enqueueChunk) {
		_, err := s.exec(ctx, `
			UPDATE ingest_queue SET available_at = ?, claimed_by = NULL, last_error = ?, attempts = attempts - 1
			WHERE id IN (`+placeholders(len(chunk))+`)`,
			append([]any{db.Millis(retryAt), reason}, chunk...)...)
		if err != nil {
			return err
		}
	}
	return nil
}

// FailEvent moves an item that cannot be processed out of the queue into ingest_failed, where
// it is kept for inspection until PurgeFailedEvents removes it.
func (s *Store) FailEvent(ctx context.Context, id int64, reason string) error {
	return s.tx(ctx, func(q *queries) error {
		_, err := q.exec(ctx, `
			INSERT INTO ingest_failed (project_id, kind, event_id, payload, received_at, attempts, last_error, failed_at)
			SELECT project_id, kind, event_id, payload, received_at, attempts, ?, ? FROM ingest_queue WHERE id = ?`,
			reason, q.nowMillis(), id)
		if err != nil {
			return err
		}
		_, err = q.exec(ctx, `DELETE FROM ingest_queue WHERE id = ?`, id)
		return err
	})
}

// FailedEvent is an item that was set aside after it could not be processed.
type FailedEvent struct {
	ID         int64
	ProjectID  int64
	Kind       string
	EventID    string
	Payload    []byte
	ReceivedAt time.Time
	Attempts   int
	LastError  string
	FailedAt   time.Time
}

func (q *queries) FailedEvents(ctx context.Context, projectID int64) ([]FailedEvent, error) {
	rows, err := q.query(ctx, `
		SELECT id, project_id, kind, event_id, payload, received_at, attempts, last_error, failed_at
		FROM ingest_failed WHERE project_id = ? ORDER BY id`, projectID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []FailedEvent
	for rows.Next() {
		var (
			f                FailedEvent
			received, failed int64
		)
		if err := rows.Scan(&f.ID, &f.ProjectID, &f.Kind, &f.EventID, &f.Payload, &received, &f.Attempts, &f.LastError, &failed); err != nil {
			return nil, err
		}
		f.ReceivedAt, f.FailedAt = db.FromMillis(received), db.FromMillis(failed)
		out = append(out, f)
	}
	return out, rows.Err()
}

// PurgeFailedEvents deletes failed items set aside before the given time.
func (s *Store) PurgeFailedEvents(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.exec(ctx, `DELETE FROM ingest_failed WHERE failed_at < ?`, db.Millis(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
