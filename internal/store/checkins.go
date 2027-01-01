package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/traceletsh/tracelet/internal/db"
	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/monitor"
)

var (
	// ErrMonitorLimit is returned when a check-in would create a monitor past the project's cap.
	ErrMonitorLimit = errors.New("too many monitors in the project")
	// ErrNoRun is returned for a check-in on the latest run when the monitor has none running.
	ErrNoRun = errors.New("no run in progress")
)

// CheckInResult says what a recorded check-in did.
type CheckInResult struct {
	ID string
	// Queued is set when a failure was queued as an event, so the digester can be woken.
	Queued bool
}

// RecordCheckIn stores a run's check-in for the project, creating its monitor on first use, and
// queues an issue event when the run's failure calls for one, all in one transaction.
// latest asks to finish the monitor's most recent run in progress instead of c.ID.
func (s *Store) RecordCheckIn(ctx context.Context, projectID int64, c monitor.CheckIn, latest bool, maxPerProject int) (CheckInResult, error) {
	var res CheckInResult
	err := s.tx(ctx, func(q *queries) error {
		res = CheckInResult{}
		live, err := q.liveProjects(ctx, []int64{projectID}, " FOR NO KEY UPDATE")
		if err != nil {
			return err
		}
		if !live[projectID] {
			return ErrNotFound
		}
		m, err := q.upsertMonitor(ctx, projectID, c, maxPerProject, s.now())
		if err != nil {
			return err
		}
		envID, h, err := q.lockEnvironment(ctx, m.ID, c.Environment)
		if err != nil {
			return err
		}
		run, err := q.findRun(ctx, m.ID, c.Environment, c.ID, latest)
		if err != nil {
			return err
		}
		if run == nil && latest {
			return ErrNoRun
		}
		if run == nil && c.ID == "" {
			c.ID = monitor.NewCheckInID()
		}
		if run != nil {
			c.ID = run.checkInID
		}
		res.ID = c.ID

		finished := false
		switch {
		case run == nil:
			if err := q.insertRun(ctx, m.ID, c); err != nil {
				return err
			}
			finished = c.Status.Finished()
			// A new run sets when the next one is due; finishing a run does not.
			if err := q.touchEnvironment(ctx, envID, m, c.Time, true); err != nil {
				return err
			}
		case run.status.Finished():
			// SDKs may send a run's start after its end; the end stands.
			return nil
		case c.Status.Finished():
			if err := q.finishRun(ctx, run.id, run.startedAt, c); err != nil {
				return err
			}
			finished = true
			if err := q.touchEnvironment(ctx, envID, m, c.Time, false); err != nil {
				return err
			}
		default:
			return nil
		}
		if !finished {
			return nil
		}
		next, raise := m.Finish(h, c.Status)
		if err := q.setHealth(ctx, envID, next); err != nil {
			return err
		}
		if raise {
			res.Queued = true
			return q.queueFailure(ctx, monitor.Failure{
				Monitor: m, Environment: c.Environment, Status: c.Status, Release: c.Release, TraceID: c.TraceID, Time: c.Time,
			}, c.Time)
		}
		return nil
	})
	return res, err
}

func (q *queries) upsertMonitor(ctx context.Context, projectID int64, c monitor.CheckIn, maxPerProject int, now time.Time) (monitor.Monitor, error) {
	m, err := q.monitorBySlug(ctx, projectID, c.Slug, true)
	switch {
	case errors.Is(err, ErrNotFound):
		var n int
		if err := q.writeRow(ctx, `SELECT COUNT(*) FROM monitors WHERE project_id = ?`, projectID).Scan(&n); err != nil {
			return m, err
		}
		if maxPerProject > 0 && n >= maxPerProject {
			return m, ErrMonitorLimit
		}
		m = monitor.New(projectID, c.Slug, c.Config, now)
		if c.Name != "" {
			m.Name = c.Name
		}
		return m, q.insertMonitor(ctx, &m)
	case err != nil:
		return m, err
	case c.Config != nil:
		m.Apply(c.Config)
		return m, q.saveMonitorConfig(ctx, m)
	}
	return m, nil
}

// lockEnvironment returns the monitor's state in env, creating it, and locks it on Postgres
// so concurrent check-ins of the monitor count one after the other.
func (q *queries) lockEnvironment(ctx context.Context, monitorID int64, env string) (int64, monitor.Health, error) {
	if _, err := q.exec(ctx, `
		INSERT INTO monitor_environments (monitor_id, environment, status) VALUES (?, ?, ?)
		ON CONFLICT (monitor_id, environment) DO NOTHING`, monitorID, env, string(monitor.Pending)); err != nil {
		return 0, monitor.Health{}, err
	}
	query := `SELECT id, status, failures, oks FROM monitor_environments WHERE monitor_id = ? AND environment = ?`
	if q.dialect == db.Postgres {
		query += ` FOR UPDATE`
	}
	var (
		id     int64
		status string
		h      monitor.Health
	)
	err := q.writeRow(ctx, query, monitorID, env).Scan(&id, &status, &h.Failures, &h.OKs)
	h.State = monitor.State(status)
	return id, h, err
}

type run struct {
	id        int64
	checkInID string
	status    monitor.Status
	startedAt time.Time
}

func (q *queries) findRun(ctx context.Context, monitorID int64, env, checkInID string, latest bool) (*run, error) {
	var row *sql.Row
	switch {
	case latest:
		row = q.writeRow(ctx, `
			SELECT id, check_in_id, status, started_at FROM monitor_checkins
			WHERE monitor_id = ? AND environment = ? AND status = ?
			ORDER BY started_at DESC, id DESC LIMIT 1`, monitorID, env, string(monitor.InProgress))
	case checkInID != "":
		row = q.writeRow(ctx, `
			SELECT id, check_in_id, status, started_at FROM monitor_checkins
			WHERE monitor_id = ? AND check_in_id = ?`, monitorID, checkInID)
	default:
		return nil, nil
	}
	var (
		r       run
		status  string
		started int64
	)
	err := row.Scan(&r.id, &r.checkInID, &status, &started)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	r.status, r.startedAt = monitor.Status(status), db.FromMillis(started)
	return &r, err
}

func (q *queries) insertRun(ctx context.Context, monitorID int64, c monitor.CheckIn) error {
	started := c.Time
	var finished, duration sql.NullInt64
	if c.Status.Finished() {
		if c.Duration != nil {
			started = c.Time.Add(-*c.Duration)
			duration = sql.NullInt64{Int64: c.Duration.Milliseconds(), Valid: true}
		}
		finished = sql.NullInt64{Int64: db.Millis(c.Time), Valid: true}
	}
	_, err := q.exec(ctx, `
		INSERT INTO monitor_checkins (monitor_id, environment, check_in_id, status, started_at, finished_at,
			duration_ms, release, trace_id, received_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		monitorID, c.Environment, c.ID, string(c.Status), db.Millis(started), finished, duration,
		nullString(c.Release), nullString(c.TraceID), db.Millis(c.Time))
	return err
}

func (q *queries) finishRun(ctx context.Context, id int64, started time.Time, c monitor.CheckIn) error {
	d := c.Time.Sub(started)
	if c.Duration != nil {
		d = *c.Duration
	}
	_, err := q.exec(ctx, `
		UPDATE monitor_checkins SET status = ?, finished_at = ?, duration_ms = ?,
			release = COALESCE(release, ?), trace_id = COALESCE(trace_id, ?)
		WHERE id = ?`,
		string(c.Status), db.Millis(c.Time), max(d.Milliseconds(), 0), nullString(c.Release), nullString(c.TraceID), id)
	return err
}

// touchEnvironment records a check-in's time and, for a new run, when the next run is due.
func (q *queries) touchEnvironment(ctx context.Context, envID int64, m monitor.Monitor, at time.Time, newRun bool) error {
	if !newRun || m.Schedule == nil {
		_, err := q.exec(ctx, `UPDATE monitor_environments SET last_checkin_at = ? WHERE id = ?`, db.Millis(at), envID)
		return err
	}
	_, err := q.exec(ctx, `UPDATE monitor_environments SET last_checkin_at = ?, next_expected_at = ? WHERE id = ?`,
		db.Millis(at), db.Millis(m.Schedule.Next(at)), envID)
	return err
}

func (q *queries) setHealth(ctx context.Context, envID int64, h monitor.Health) error {
	_, err := q.exec(ctx, `UPDATE monitor_environments SET status = ?, failures = ?, oks = ? WHERE id = ?`,
		string(h.State), h.Failures, h.OKs, envID)
	return err
}

// queueFailure queues the failure as an event, in the caller's transaction, so a failure is
// never counted without its issue being raised.
func (q *queries) queueFailure(ctx context.Context, f monitor.Failure, received time.Time) error {
	id := monitor.NewCheckInID()
	return q.queueEvent(ctx, f.Monitor.ProjectID, id, f.Event(id), received)
}

// queueEvent queues an event Tracelet raised itself for the digester.
func (q *queries) queueEvent(ctx context.Context, projectID int64, id string, e *event.Event, received time.Time) error {
	payload, err := json.Marshal(e)
	if err != nil {
		return err
	}
	queued := []QueuedEvent{{ProjectID: projectID, Kind: KindEvent, EventID: id, Payload: payload, ReceivedAt: received}}
	if err := q.insertQueued(ctx, queued); err != nil {
		return err
	}
	return q.countReceived(ctx, queued)
}
