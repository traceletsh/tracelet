package store

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/traceletsh/tracelet/internal/db"
	"github.com/traceletsh/tracelet/internal/health"
)

type bucketKey struct {
	release, environment string
	kind                 health.Kind
	hour                 int64
}

type userKey struct {
	release, environment string
	day                  int64
	user                 string
}

// RecordHealth counts reports of one project. Reports that started too long ago or in the
// future are dropped. A session counts once, under the worst outcome it reported.
func (s *Store) RecordHealth(ctx context.Context, projectID int64, reports []health.Report) error {
	now := s.now()
	reports = slices.DeleteFunc(slices.Clone(reports), func(r health.Report) bool {
		return r.Release == "" || r.Count < 1 || !r.Fresh(now)
	})
	if len(reports) == 0 {
		return nil
	}
	// Rows are touched in one order, releases, then sessions, buckets and users each sorted,
	// so concurrent batches wait for each other instead of deadlocking.
	slices.SortStableFunc(reports, func(a, b health.Report) int { return cmp.Compare(a.SessionID, b.SessionID) })
	return s.tx(ctx, func(q *queries) error {
		live, err := q.liveProjects(ctx, []int64{projectID}, " FOR KEY SHARE")
		if err != nil || !live[projectID] {
			return err
		}
		if err := q.touchHealthReleases(ctx, projectID, reports); err != nil {
			return err
		}
		deltas := map[bucketKey]*[5]int64{}
		add := func(k bucketKey, o health.Outcome, n int64) {
			if deltas[k] == nil {
				deltas[k] = &[5]int64{}
			}
			deltas[k][o] += n
		}
		users := map[userKey]health.Outcome{}
		for _, r := range reports {
			started := r.Started.UTC()
			k := bucketKey{r.Release, r.Environment, r.Kind, db.Millis(started.Truncate(time.Hour))}
			if r.User != "" {
				u := userKey{r.Release, r.Environment, db.Millis(started.Truncate(24 * time.Hour)), r.User}
				users[u] = max(users[u], r.Outcome)
			}
			if r.SessionID == "" {
				add(k, r.Outcome, r.Count)
				continue
			}
			prev, isNew, err := q.trackSession(ctx, projectID, r, k, now)
			if err != nil {
				return err
			}
			switch {
			case isNew:
				add(k, r.Outcome, 1)
			case r.Outcome > prev.outcome:
				add(prev.key, prev.outcome, -1)
				add(prev.key, r.Outcome, 1)
			}
		}
		if err := q.addBuckets(ctx, projectID, deltas); err != nil {
			return err
		}
		return q.addUsers(ctx, projectID, users)
	})
}

func (q *queries) touchHealthReleases(ctx context.Context, projectID int64, reports []health.Report) error {
	seen := map[string]*seenRange{}
	for _, r := range reports {
		if seen[r.Release] == nil {
			seen[r.Release] = &seenRange{}
		}
		seen[r.Release].add(db.Millis(r.Started))
	}
	versions := make([]string, 0, len(seen))
	for v := range seen {
		versions = append(versions, v)
	}
	slices.Sort(versions)
	for _, v := range versions {
		r := seen[v]
		_, err := q.exec(ctx, `
			INSERT INTO releases (project_id, version, first_seen_at, last_seen_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (project_id, version) DO UPDATE SET
				first_seen_at = CASE WHEN excluded.first_seen_at < releases.first_seen_at THEN excluded.first_seen_at ELSE releases.first_seen_at END,
				last_seen_at = CASE WHEN excluded.last_seen_at > releases.last_seen_at THEN excluded.last_seen_at ELSE releases.last_seen_at END`,
			projectID, v, r.first, r.last)
		if err != nil {
			return err
		}
	}
	return nil
}

type trackedSession struct {
	key     bucketKey
	outcome health.Outcome
}

// trackSession records a session's latest report and returns what it had reported before.
// A session keeps the release, environment and hour it started with.
func (q *queries) trackSession(ctx context.Context, projectID int64, r health.Report, k bucketKey, now time.Time) (trackedSession, bool, error) {
	res, err := q.exec(ctx, `
		INSERT INTO health_sessions (project_id, session_id, release, environment, kind, hour, user_hash, outcome, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (project_id, session_id) DO NOTHING`,
		projectID, r.SessionID, k.release, k.environment, k.kind, k.hour, nullString(r.User), r.Outcome, db.Millis(now))
	if err != nil {
		return trackedSession{}, false, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return trackedSession{}, n == 1, err
	}
	query := `SELECT release, environment, kind, hour, outcome FROM health_sessions WHERE project_id = ? AND session_id = ?`
	if q.dialect == db.Postgres {
		query += " FOR UPDATE"
	}
	var prev trackedSession
	err = q.writeRow(ctx, query, projectID, r.SessionID).
		Scan(&prev.key.release, &prev.key.environment, &prev.key.kind, &prev.key.hour, &prev.outcome)
	if err != nil {
		return prev, false, err
	}
	_, err = q.exec(ctx, `
		UPDATE health_sessions SET outcome = CASE WHEN outcome < ? THEN ? ELSE outcome END, updated_at = ?
		WHERE project_id = ? AND session_id = ?`, r.Outcome, r.Outcome, db.Millis(now), projectID, r.SessionID)
	return prev, false, err
}

func (q *queries) addBuckets(ctx context.Context, projectID int64, deltas map[bucketKey]*[5]int64) error {
	keys := make([]bucketKey, 0, len(deltas))
	for k, d := range deltas {
		if *d != ([5]int64{}) {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b bucketKey) int {
		return cmp.Or(cmp.Compare(a.release, b.release), cmp.Compare(a.environment, b.environment),
			cmp.Compare(a.kind, b.kind), cmp.Compare(a.hour, b.hour))
	})
	for _, k := range keys {
		d := deltas[k]
		_, err := q.exec(ctx, `
			INSERT INTO health_buckets (project_id, release, environment, kind, hour, healthy, errored, abnormal, unhandled, crashed)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (project_id, release, environment, kind, hour) DO UPDATE SET
				healthy = health_buckets.healthy + excluded.healthy,
				errored = health_buckets.errored + excluded.errored,
				abnormal = health_buckets.abnormal + excluded.abnormal,
				unhandled = health_buckets.unhandled + excluded.unhandled,
				crashed = health_buckets.crashed + excluded.crashed`,
			projectID, k.release, k.environment, k.kind, k.hour,
			d[health.Healthy], d[health.Errored], d[health.Abnormal], d[health.Unhandled], d[health.Crashed])
		if err != nil {
			return err
		}
	}
	return nil
}

func (q *queries) addUsers(ctx context.Context, projectID int64, users map[userKey]health.Outcome) error {
	keys := make([]userKey, 0, len(users))
	for k := range users {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b userKey) int {
		return cmp.Or(cmp.Compare(a.release, b.release), cmp.Compare(a.environment, b.environment),
			cmp.Compare(a.day, b.day), cmp.Compare(a.user, b.user))
	})
	for _, k := range keys {
		_, err := q.exec(ctx, `
			INSERT INTO health_users (project_id, release, environment, day, user_hash, outcome) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (project_id, release, environment, day, user_hash) DO UPDATE SET
				outcome = CASE WHEN excluded.outcome > health_users.outcome THEN excluded.outcome ELSE health_users.outcome END`,
			projectID, k.release, k.environment, k.day, k.user, users[k])
		if err != nil {
			return err
		}
	}
	return nil
}

// PruneHealthSessions forgets sessions that have not reported since before, so their next
// report, if any, counts as a new session. It returns how many it removed.
func (s *Store) PruneHealthSessions(ctx context.Context, before time.Time) (int64, error) {
	return s.deleteChunks(ctx, `
		DELETE FROM health_sessions WHERE id IN (SELECT id FROM health_sessions WHERE updated_at < ? LIMIT ?)`,
		db.Millis(before))
}
