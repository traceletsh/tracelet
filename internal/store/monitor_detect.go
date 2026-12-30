package store

import (
	"context"
	"time"

	"github.com/traceletsh/tracelet/internal/db"
	"github.com/traceletsh/tracelet/internal/monitor"
)

// DetectResult counts what a detection pass found.
type DetectResult struct {
	Missed   int
	TimedOut int
	// Queued is set when failures were queued as events.
	Queued bool
}

type due struct {
	id        int64
	monitorID int64
	env       string
	at        int64
	release   string
	traceID   string
}

// DetectFailures records runs that were missed and runs that ran past their monitor's maximum
// runtime, up to limit of each. Each is claimed with a compare-and-set, so instances running the
// same pass never count one twice.
func (s *Store) DetectFailures(ctx context.Context, limit int) (DetectResult, error) {
	var res DetectResult
	now := s.now()
	missed, err := s.dueRuns(ctx, `
		SELECT me.id, me.monitor_id, me.environment, me.next_expected_at, '', ''
		FROM monitor_environments me JOIN monitors m ON m.id = me.monitor_id
		WHERE me.next_expected_at IS NOT NULL AND me.next_expected_at + m.checkin_margin * 60000 <= ?
		ORDER BY me.next_expected_at LIMIT ?`, db.Millis(now), limit)
	if err != nil {
		return res, err
	}
	for _, d := range missed {
		ok, queued, err := s.recordMissed(ctx, d, now)
		if err != nil {
			return res, err
		}
		if ok {
			res.Missed++
		}
		res.Queued = res.Queued || queued
	}
	running, err := s.dueRuns(ctx, `
		SELECT c.id, c.monitor_id, c.environment, c.started_at, COALESCE(c.release, ''), COALESCE(c.trace_id, '')
		FROM monitor_checkins c JOIN monitors m ON m.id = c.monitor_id
		WHERE c.status = 'in_progress' AND c.started_at + m.max_runtime * 60000 <= ?
		ORDER BY c.started_at LIMIT ?`, db.Millis(now), limit)
	if err != nil {
		return res, err
	}
	for _, d := range running {
		ok, queued, err := s.recordTimeout(ctx, d, now)
		if err != nil {
			return res, err
		}
		if ok {
			res.TimedOut++
		}
		res.Queued = res.Queued || queued
	}
	return res, nil
}

func (s *Store) dueRuns(ctx context.Context, query string, args ...any) ([]due, error) {
	rows, err := s.query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.id, &d.monitorID, &d.env, &d.at, &d.release, &d.traceID); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) recordMissed(ctx context.Context, d due, now time.Time) (claimed, queued bool, err error) {
	err = s.tx(ctx, func(q *queries) error {
		claimed, queued = false, false
		m, err := q.lockMonitor(ctx, d.monitorID)
		if err != nil || m.Schedule == nil {
			return ignoreNotFound(err)
		}
		expected := db.FromMillis(d.at)
		res, err := q.exec(ctx, `UPDATE monitor_environments SET next_expected_at = ? WHERE id = ? AND next_expected_at = ?`,
			db.Millis(m.Schedule.NextAfter(expected, now)), d.id, d.at)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		claimed = true
		deadline := expected.Add(time.Duration(m.Margin) * time.Minute)
		// A missed run has no release of its own; the last run's is the one still deployed.
		if err := q.writeRow(ctx, `
			SELECT COALESCE(MAX(release), '') FROM monitor_checkins WHERE id = (
				SELECT id FROM monitor_checkins WHERE monitor_id = ? AND environment = ? AND release IS NOT NULL
				ORDER BY started_at DESC, id DESC LIMIT 1)`, m.ID, d.env).Scan(&d.release); err != nil {
			return err
		}
		if _, err := q.exec(ctx, `
			INSERT INTO monitor_checkins (monitor_id, environment, check_in_id, status, started_at, finished_at,
				expected_at, release, received_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			m.ID, d.env, monitor.NewCheckInID(), string(monitor.Missed), d.at, db.Millis(deadline), d.at,
			nullString(d.release), db.Millis(now)); err != nil {
			return err
		}
		queued, err = q.finishFailure(ctx, m, d, monitor.Missed, deadline, now)
		return err
	})
	return claimed, queued, err
}

func (s *Store) recordTimeout(ctx context.Context, d due, now time.Time) (claimed, queued bool, err error) {
	err = s.tx(ctx, func(q *queries) error {
		claimed, queued = false, false
		m, err := q.lockMonitor(ctx, d.monitorID)
		if err != nil {
			return ignoreNotFound(err)
		}
		deadline := db.FromMillis(d.at).Add(time.Duration(m.MaxRuntime) * time.Minute)
		res, err := q.exec(ctx, `UPDATE monitor_checkins SET status = ?, finished_at = ?, duration_ms = ? WHERE id = ? AND status = ?`,
			string(monitor.Timeout), db.Millis(deadline), deadline.Sub(db.FromMillis(d.at)).Milliseconds(), d.id, string(monitor.InProgress))
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		claimed = true
		queued, err = q.finishFailure(ctx, m, d, monitor.Timeout, deadline, now)
		return err
	})
	return claimed, queued, err
}

func (q *queries) finishFailure(ctx context.Context, m monitor.Monitor, d due, status monitor.Status, at, now time.Time) (bool, error) {
	envID, h, err := q.lockEnvironment(ctx, m.ID, d.env)
	if err != nil {
		return false, err
	}
	next, raise := m.Finish(h, status)
	if err := q.setHealth(ctx, envID, next); err != nil || !raise {
		return false, err
	}
	return true, q.queueFailure(ctx, monitor.Failure{
		Monitor: m, Environment: d.env, Status: status, Release: d.release, TraceID: d.traceID, Time: at,
	}, now)
}

// lockMonitor loads a monitor after locking its project, the order every monitor write takes
// its locks in.
func (q *queries) lockMonitor(ctx context.Context, id int64) (monitor.Monitor, error) {
	var projectID int64
	if err := q.writeRow(ctx, `SELECT project_id FROM monitors WHERE id = ?`, id).Scan(&projectID); err != nil {
		return monitor.Monitor{}, notFound(err)
	}
	live, err := q.liveProjects(ctx, []int64{projectID}, " FOR NO KEY UPDATE")
	if err != nil {
		return monitor.Monitor{}, err
	}
	if !live[projectID] {
		return monitor.Monitor{}, ErrNotFound
	}
	return q.monitorByID(ctx, id)
}
