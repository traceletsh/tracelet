package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/traceletsh/tracelet/internal/db"
	"github.com/traceletsh/tracelet/internal/monitor"
)

const monitorColumns = `id, project_id, slug, name, schedule_type, schedule, timezone, checkin_margin, max_runtime,
	failure_threshold, recovery_threshold, muted, created_at`

type scanner interface{ Scan(dest ...any) error }

func scanMonitor(row scanner) (monitor.Monitor, error) {
	var (
		m          monitor.Monitor
		typ, value sql.NullString
		timezone   string
		created    int64
	)
	err := row.Scan(&m.ID, &m.ProjectID, &m.Slug, &m.Name, &typ, &value, &timezone, &m.Margin, &m.MaxRuntime,
		&m.FailureThreshold, &m.RecoveryThreshold, &m.Muted, &created)
	if err != nil {
		return m, notFound(err)
	}
	m.CreatedAt = db.FromMillis(created)
	if typ.Valid {
		// A stored schedule was valid when saved; a timezone since dropped from the zone
		// database leaves the monitor without one rather than unreadable.
		if s, err := monitor.ParseSchedule(typ.String, value.String, timezone); err == nil {
			m.Schedule = s
		}
	}
	return m, nil
}

func ignoreNotFound(err error) error {
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

func (q *queries) monitorBySlug(ctx context.Context, projectID int64, slug string, write bool) (monitor.Monitor, error) {
	query := `SELECT ` + monitorColumns + ` FROM monitors WHERE project_id = ? AND slug = ?`
	if write {
		return scanMonitor(q.writeRow(ctx, query, projectID, slug))
	}
	return scanMonitor(q.queryRow(ctx, query, projectID, slug))
}

func (q *queries) monitorByID(ctx context.Context, id int64) (monitor.Monitor, error) {
	return scanMonitor(q.writeRow(ctx, `SELECT `+monitorColumns+` FROM monitors WHERE id = ?`, id))
}

func scheduleColumns(m monitor.Monitor) (typ, value sql.NullString, timezone string) {
	timezone = monitor.DefaultTimezone
	if m.Schedule != nil {
		typ = sql.NullString{String: m.Schedule.Type, Valid: true}
		value = sql.NullString{String: m.Schedule.Value, Valid: true}
		timezone = m.Schedule.Timezone
	}
	return typ, value, timezone
}

func (q *queries) insertMonitor(ctx context.Context, m *monitor.Monitor) error {
	typ, value, timezone := scheduleColumns(*m)
	return conflict(q.writeRow(ctx, `
		INSERT INTO monitors (project_id, slug, name, schedule_type, schedule, timezone, checkin_margin, max_runtime,
			failure_threshold, recovery_threshold, muted, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		m.ProjectID, m.Slug, m.Name, typ, value, timezone, m.Margin, m.MaxRuntime, m.FailureThreshold,
		m.RecoveryThreshold, m.Muted, db.Millis(m.CreatedAt)).Scan(&m.ID))
}

// saveMonitorConfig stores a monitor's settings. Without a schedule nothing is expected, so no
// run can be missed.
func (q *queries) saveMonitorConfig(ctx context.Context, m monitor.Monitor) error {
	typ, value, timezone := scheduleColumns(m)
	if _, err := q.exec(ctx, `
		UPDATE monitors SET name = ?, schedule_type = ?, schedule = ?, timezone = ?, checkin_margin = ?, max_runtime = ?,
			failure_threshold = ?, recovery_threshold = ?, muted = ?
		WHERE id = ?`,
		m.Name, typ, value, timezone, m.Margin, m.MaxRuntime, m.FailureThreshold, m.RecoveryThreshold, m.Muted, m.ID); err != nil {
		return err
	}
	if m.Schedule == nil {
		_, err := q.exec(ctx, `UPDATE monitor_environments SET next_expected_at = NULL WHERE monitor_id = ?`, m.ID)
		return err
	}
	return nil
}

// MonitorRow is a monitor in one environment, with its latest runs, newest first.
type MonitorRow struct {
	Monitor     monitor.Monitor
	Environment string
	State       monitor.State
	LastCheckIn sql.NullInt64
	NextExpect  sql.NullInt64
	Recent      []Run
}

// Run is one stored run of a monitor.
type Run struct {
	ID          int64
	CheckInID   string
	Environment string
	Status      monitor.Status
	StartedAt   int64
	FinishedAt  sql.NullInt64
	DurationMS  sql.NullInt64
	ExpectedAt  sql.NullInt64
	Release     string
	TraceID     string
}

const runColumns = `id, check_in_id, environment, status, started_at, finished_at, duration_ms, expected_at,
	COALESCE(release, ''), COALESCE(trace_id, '')`

func scanRun(row scanner) (Run, error) {
	var r Run
	var status string
	err := row.Scan(&r.ID, &r.CheckInID, &r.Environment, &status, &r.StartedAt, &r.FinishedAt, &r.DurationMS,
		&r.ExpectedAt, &r.Release, &r.TraceID)
	r.Status = monitor.Status(status)
	return r, err
}

// MonitorFilter narrows a monitor list.
type MonitorFilter struct {
	ProjectIDs   []int64
	Environments []string
	// Recent is how many of each row's latest runs to include.
	Recent int
}

// ListMonitors returns a row per monitor and environment it ran in, failing ones first. A
// monitor that never ran shows once, with no environment.
func (s *Store) ListMonitors(ctx context.Context, f MonitorFilter) ([]MonitorRow, error) {
	if len(f.ProjectIDs) == 0 {
		return nil, nil
	}
	args := []any{}
	for _, id := range f.ProjectIDs {
		args = append(args, id)
	}
	where := `m.project_id IN (` + placeholders(len(f.ProjectIDs)) + `)`
	if len(f.Environments) > 0 {
		where += ` AND me.environment IN (` + placeholders(len(f.Environments)) + `)`
		for _, e := range f.Environments {
			args = append(args, e)
		}
	}
	join := `LEFT JOIN`
	if len(f.Environments) > 0 {
		join = `JOIN`
	}
	rows, err := s.query(ctx, `
		SELECT m.id, m.project_id, m.slug, m.name, m.schedule_type, m.schedule, m.timezone, m.checkin_margin,
			m.max_runtime, m.failure_threshold, m.recovery_threshold, m.muted, m.created_at,
			COALESCE(me.environment, ''), COALESCE(me.status, 'pending'), me.last_checkin_at, me.next_expected_at
		FROM monitors m `+join+` monitor_environments me ON me.monitor_id = m.id
		WHERE `+where+`
		ORDER BY CASE COALESCE(me.status, 'pending') WHEN 'failing' THEN 0 WHEN 'pending' THEN 2 ELSE 1 END,
			m.name, m.id, me.environment`, args...)
	if err != nil {
		return nil, err
	}
	var out []MonitorRow
	err = func() error {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var r MonitorRow
			var state string
			m, err := scanMonitor(multiScanner{rows, []any{&r.Environment, &state, &r.LastCheckIn, &r.NextExpect}})
			if err != nil {
				return err
			}
			r.Monitor, r.State = m, monitor.State(state)
			out = append(out, r)
		}
		return rows.Err()
	}()
	if err != nil || f.Recent <= 0 {
		return out, err
	}
	for i := range out {
		if out[i].Environment == "" {
			continue
		}
		out[i].Recent, _, err = s.MonitorRuns(ctx, out[i].Monitor.ID, out[i].Environment, 0, f.Recent)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// multiScanner scans a monitor's columns followed by extra ones.
type multiScanner struct {
	rows  *sql.Rows
	extra []any
}

func (m multiScanner) Scan(dest ...any) error { return m.rows.Scan(append(dest, m.extra...)...) }

// MonitorRuns returns a monitor's runs in env, newest first, before the run with id before
// when it is set. next is the id to pass for the following page, 0 at the end.
func (s *Store) MonitorRuns(ctx context.Context, monitorID int64, env string, before int64, limit int) (runs []Run, next int64, err error) {
	query := `SELECT ` + runColumns + ` FROM monitor_checkins WHERE monitor_id = ? AND environment = ?`
	args := []any{monitorID, env}
	if before > 0 {
		query += ` AND (started_at, id) < (SELECT started_at, id FROM monitor_checkins WHERE id = ?)`
		args = append(args, before)
	}
	query += ` ORDER BY started_at DESC, id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, 0, err
		}
		runs = append(runs, r)
	}
	if len(runs) > limit {
		runs = runs[:limit]
		next = runs[limit-1].ID
	}
	return runs, next, rows.Err()
}

// GetMonitor returns a monitor of one of projectIDs, with its state in each environment.
func (s *Store) GetMonitor(ctx context.Context, projectIDs []int64, id int64) (monitor.Monitor, []MonitorRow, error) {
	m, err := scanMonitor(s.queryRow(ctx, `SELECT `+monitorColumns+` FROM monitors WHERE id = ?`, id))
	if err != nil {
		return m, nil, err
	}
	if !containsID(projectIDs, m.ProjectID) {
		return m, nil, ErrNotFound
	}
	rows, err := s.ListMonitors(ctx, MonitorFilter{ProjectIDs: []int64{m.ProjectID}})
	if err != nil {
		return m, nil, err
	}
	var envs []MonitorRow
	for _, r := range rows {
		if r.Monitor.ID == id && r.Environment != "" {
			envs = append(envs, r)
		}
	}
	return m, envs, nil
}

func containsID(ids []int64, id int64) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

// CreateMonitor adds a monitor, for jobs that check in over HTTP without sending settings.
func (s *Store) CreateMonitor(ctx context.Context, m *monitor.Monitor) error {
	m.CreatedAt = s.now()
	return s.insertMonitor(ctx, m)
}

// UpdateMonitor saves a monitor's settings. A new schedule takes effect from the next run.
func (s *Store) UpdateMonitor(ctx context.Context, m monitor.Monitor) error {
	return s.tx(ctx, func(q *queries) error {
		if _, err := q.lockMonitor(ctx, m.ID); err != nil {
			return err
		}
		return q.saveMonitorConfig(ctx, m)
	})
}

// DeleteMonitor removes a monitor and its runs. Issues it raised stay.
func (s *Store) DeleteMonitor(ctx context.Context, id int64) error {
	res, err := s.exec(ctx, `DELETE FROM monitors WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
