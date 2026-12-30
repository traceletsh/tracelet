package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/db"
)

// IngestKey is what ingestion needs to know about a client key to accept an event.
type IngestKey struct {
	ID        int64
	ProjectID int64
	Active    bool
	RateLimit *RateLimit
	// SpanRateLimit and LogRateLimit are the key's own; nil leaves them to the server's defaults.
	SpanRateLimit *RateLimit
	LogRateLimit  *RateLimit
	// Scrub is the project's ScrubData.
	Scrub bool
}

func (q *queries) IngestKey(ctx context.Context, publicKey string) (IngestKey, error) {
	var (
		k      IngestKey
		limits rateLimitColumns
	)
	err := q.queryRow(ctx, `
		SELECT k.id, k.project_id, k.is_active, p.scrub_data, `+rateLimitSelect+`
		FROM project_keys k JOIN projects p ON p.id = k.project_id
		WHERE k.public_key = ?`, publicKey).
		Scan(append([]any{&k.ID, &k.ProjectID, &k.Active, &k.Scrub}, limits.dest()...)...)
	if err != nil {
		return IngestKey{}, notFound(err)
	}
	k.RateLimit, k.SpanRateLimit, k.LogRateLimit = limits.limits()
	return k, nil
}

// Queue kinds name the format of a queued payload, which decides how it is processed.
const (
	// KindSentryEvent is an error or message event from a Sentry SDK, as JSON.
	KindSentryEvent = "sentry.event"
	// KindEvent is an event an intake already put in Tracelet's own model, as JSON.
	KindEvent = "event"
)

// QueuedEvent is one item waiting to be processed. Payload is the raw data the client sent.
type QueuedEvent struct {
	ProjectID  int64
	Kind       string
	EventID    string
	Payload    []byte
	ReceivedAt time.Time
}

// SQLite allows 32766 bound parameters per statement; this stays far below it.
const enqueueChunk = 100

// EnqueueEvents stores a batch of events in one transaction and counts them on their projects.
// Events of projects deleted since their key was looked up are dropped.
func (s *Store) EnqueueEvents(ctx context.Context, events []QueuedEvent) error {
	if len(events) == 0 {
		return nil
	}
	return s.tx(ctx, func(q *queries) error {
		live, err := q.existingProjects(ctx, events)
		if err != nil {
			return err
		}
		kept := events[:0:0]
		for _, e := range events {
			if live[e.ProjectID] {
				kept = append(kept, e)
			}
		}
		for chunk := range slices.Chunk(kept, enqueueChunk) {
			if err := q.insertQueued(ctx, chunk); err != nil {
				return err
			}
		}
		return q.countReceived(ctx, kept)
	})
}

func (q *queries) existingProjects(ctx context.Context, events []QueuedEvent) (map[int64]bool, error) {
	ids := []int64{}
	for _, e := range events {
		if !slices.Contains(ids, e.ProjectID) {
			ids = append(ids, e.ProjectID)
		}
	}
	// Holds off a concurrent project delete until commit, so the inserts cannot violate the
	// foreign key. It takes the lock countReceived's UPDATE needs, in id order, so concurrent
	// batches for the same projects wait for each other instead of deadlocking.
	return q.liveProjects(ctx, ids, " FOR NO KEY UPDATE")
}

// liveProjects returns which of ids still exist, locking their rows on Postgres with lock.
// SQLite needs no lock: the transaction already holds the write lock.
func (q *queries) liveProjects(ctx context.Context, ids []int64, lock string) (map[int64]bool, error) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	query := `SELECT id FROM projects WHERE id IN (` + placeholders(len(args)) + `) ORDER BY id`
	if q.dialect == db.Postgres {
		query += lock
	}
	rows, err := q.write.QueryContext(ctx, q.dialect.Rebind(query), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	live := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		live[id] = true
	}
	return live, rows.Err()
}

func (q *queries) insertQueued(ctx context.Context, events []QueuedEvent) error {
	var b strings.Builder
	// available_at is when a row may next be claimed: right away for new rows; a claim pushes it
	// past the lease, so rows of a processor that died become claimable again on their own.
	b.WriteString(`INSERT INTO ingest_queue (project_id, kind, event_id, payload, received_at, available_at) VALUES `)
	args := make([]any, 0, len(events)*6)
	for i, e := range events {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("(?, ?, ?, ?, ?, ?)")
		received := db.Millis(e.ReceivedAt)
		args = append(args, e.ProjectID, e.Kind, e.EventID, e.Payload, received, received)
	}
	_, err := q.exec(ctx, b.String(), args...)
	return err
}

func (q *queries) countReceived(ctx context.Context, events []QueuedEvent) error {
	type stats struct {
		count       int64
		first, last int64
	}
	byProject := map[int64]*stats{}
	order := []int64{}
	for _, e := range events {
		at := db.Millis(e.ReceivedAt)
		st := byProject[e.ProjectID]
		if st == nil {
			st = &stats{first: at, last: at}
			byProject[e.ProjectID] = st
			order = append(order, e.ProjectID)
		}
		st.count++
		st.first, st.last = min(st.first, at), max(st.last, at)
	}
	for _, id := range order {
		st := byProject[id]
		_, err := q.exec(ctx, `
			UPDATE projects SET
				received_events = received_events + ?,
				first_event_at = COALESCE(first_event_at, ?),
				last_event_at = CASE WHEN last_event_at IS NULL OR last_event_at < ? THEN ? ELSE last_event_at END
			WHERE id = ?`, st.count, st.first, st.last, st.last, id)
		if err != nil {
			return err
		}
	}
	return nil
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}
