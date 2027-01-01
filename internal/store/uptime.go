package store

import (
	"context"
	"database/sql"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/traceletsh/tracelet/internal/db"
	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/grouping"
	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/uptime"
)

var ErrUptimeLimit = errors.New("too many uptime checks in the project")

const uptimeColumns = `id, project_id, name, url, method, interval_seconds, timeout_seconds, expected_status,
	COALESCE(body_contains, ''), environment, trace_requests, failure_threshold, recovery_threshold, muted, paused,
	created_at`

func scanUptimeCheck(row scanner, extra ...any) (uptime.Check, error) {
	var (
		c                 uptime.Check
		interval, timeout int64
		statuses          string
		created           int64
	)
	err := row.Scan(append([]any{&c.ID, &c.ProjectID, &c.Name, &c.URL, &c.Method, &interval, &timeout, &statuses,
		&c.BodyContains, &c.Environment, &c.TraceRequests, &c.FailureThreshold, &c.RecoveryThreshold, &c.Muted,
		&c.Paused, &created}, extra...)...)
	if err != nil {
		return c, notFound(err)
	}
	c.Interval, c.Timeout = time.Duration(interval)*time.Second, time.Duration(timeout)*time.Second
	c.CreatedAt = db.FromMillis(created)
	if c.Statuses, err = uptime.ParseStatuses(statuses); err != nil {
		c.Statuses = uptime.DefaultStatuses
	}
	return c, nil
}

func uptimeSettings(c uptime.Check) []any {
	return []any{c.Name, c.URL, c.Method, int64(c.Interval / time.Second), int64(c.Timeout / time.Second),
		c.Statuses.String(), nullString(c.BodyContains), c.Environment, c.TraceRequests, c.FailureThreshold,
		c.RecoveryThreshold, c.Muted, c.Paused}
}

// CreateUptimeCheck adds a check, up to maxPerProject in its project. Its first request is
// made right away.
func (s *Store) CreateUptimeCheck(ctx context.Context, c *uptime.Check, maxPerProject int) error {
	return s.tx(ctx, func(q *queries) error {
		live, err := q.liveProjects(ctx, []int64{c.ProjectID}, " FOR NO KEY UPDATE")
		if err != nil {
			return err
		}
		if !live[c.ProjectID] {
			return ErrNotFound
		}
		var n int
		if err := q.writeRow(ctx, `SELECT COUNT(*) FROM uptime_checks WHERE project_id = ?`, c.ProjectID).Scan(&n); err != nil {
			return err
		}
		if maxPerProject > 0 && n >= maxPerProject {
			return ErrUptimeLimit
		}
		c.CreatedAt = s.now()
		args := append([]any{c.ProjectID}, uptimeSettings(*c)...)
		args = append(args, string(monitor.Pending), db.Millis(c.CreatedAt), db.Millis(c.CreatedAt))
		return q.writeRow(ctx, `
			INSERT INTO uptime_checks (project_id, name, url, method, interval_seconds, timeout_seconds,
				expected_status, body_contains, environment, trace_requests, failure_threshold, recovery_threshold,
				muted, paused, state, next_run_at, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`, args...).Scan(&c.ID)
	})
}

// UpdateUptimeCheck saves a check's settings and requests its URL again right away, so the
// new settings show at once.
func (s *Store) UpdateUptimeCheck(ctx context.Context, c uptime.Check) error {
	return s.tx(ctx, func(q *queries) error {
		if _, _, err := q.lockUptimeCheck(ctx, c.ID); err != nil {
			return err
		}
		args := append(uptimeSettings(c), db.Millis(s.now()), c.ID)
		_, err := q.exec(ctx, `
			UPDATE uptime_checks SET name = ?, url = ?, method = ?, interval_seconds = ?, timeout_seconds = ?,
				expected_status = ?, body_contains = ?, environment = ?, trace_requests = ?, failure_threshold = ?,
				recovery_threshold = ?, muted = ?, paused = ?, next_run_at = ?
			WHERE id = ?`, args...)
		return err
	})
}

// DeleteUptimeCheck removes a check and its results. Issues it raised stay.
func (s *Store) DeleteUptimeCheck(ctx context.Context, id int64) error {
	res, err := s.exec(ctx, `DELETE FROM uptime_checks WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// UptimeState is where a check stands after its latest results.
type UptimeState struct {
	monitor.Health
	// Since is when the latest run of failures or successes began: when a failing check went
	// down.
	Since         sql.NullInt64
	LastCheckedAt sql.NullInt64
	NextRunAt     int64
	CertExpiresAt sql.NullInt64
}

const uptimeStateColumns = `state, failures, oks, streak_since, last_checked_at, next_run_at, cert_expires_at`

func (st *UptimeState) dest(state *string) []any {
	return []any{state, &st.Failures, &st.OKs, &st.Since, &st.LastCheckedAt, &st.NextRunAt, &st.CertExpiresAt}
}

// lockUptimeCheck loads a check and its state after locking its project, then the check, the
// order every write to a check takes its locks in.
func (q *queries) lockUptimeCheck(ctx context.Context, id int64) (uptime.Check, UptimeState, error) {
	var (
		st        UptimeState
		state     string
		projectID int64
	)
	if err := q.writeRow(ctx, `SELECT project_id FROM uptime_checks WHERE id = ?`, id).Scan(&projectID); err != nil {
		return uptime.Check{}, st, notFound(err)
	}
	live, err := q.liveProjects(ctx, []int64{projectID}, " FOR NO KEY UPDATE")
	if err != nil {
		return uptime.Check{}, st, err
	}
	if !live[projectID] {
		return uptime.Check{}, st, ErrNotFound
	}
	query := `SELECT ` + uptimeColumns + `, ` + uptimeStateColumns + ` FROM uptime_checks WHERE id = ?`
	if q.dialect == db.Postgres {
		query += ` FOR UPDATE`
	}
	c, err := scanUptimeCheck(q.writeRow(ctx, query, id), st.dest(&state)...)
	st.State = monitor.State(state)
	return c, st, err
}

// ClaimUptimeChecks returns up to limit checks that are due and moves each one's next run on
// by its interval. Each is claimed with a compare-and-set, so instances claiming at once never
// request a URL twice. A check overdue by more than its interval, as after a restart, starts
// again at a random point in its interval, so checks that were waiting do not all run together
// from then on.
func (s *Store) ClaimUptimeChecks(ctx context.Context, limit int) ([]uptime.Check, error) {
	now := s.now()
	rows, err := s.query(ctx, `SELECT `+uptimeColumns+`, next_run_at FROM uptime_checks
		WHERE NOT paused AND next_run_at <= ? ORDER BY next_run_at LIMIT ?`, db.Millis(now), limit)
	if err != nil {
		return nil, err
	}
	type due struct {
		check uptime.Check
		at    int64
	}
	var candidates []due
	err = func() error {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var d due
			if d.check, err = scanUptimeCheck(rows, &d.at); err != nil {
				return err
			}
			candidates = append(candidates, d)
		}
		return rows.Err()
	}()
	if err != nil {
		return nil, err
	}
	var claimed []uptime.Check
	for _, d := range candidates {
		interval := d.check.Interval.Milliseconds()
		next := d.at + interval
		if next <= db.Millis(now) {
			next = db.Millis(now) + rand.Int64N(max(interval, 1)) + 1 //nolint:gosec // spreading start times needs no secure randomness.
		}
		res, err := s.exec(ctx, `UPDATE uptime_checks SET next_run_at = ? WHERE id = ? AND next_run_at = ? AND NOT paused`,
			next, d.check.ID, d.at)
		if err != nil {
			return claimed, err
		}
		if n, err := res.RowsAffected(); err != nil {
			return claimed, err
		} else if n == 1 {
			claimed = append(claimed, d.check)
		}
	}
	return claimed, nil
}

// UptimeRecorded is what recording a result changed.
type UptimeRecorded struct {
	// Queued is set when the result was queued as an issue event.
	Queued bool
	// Down and Recovered are set when the result took the check down or brought it back.
	Down      bool
	Recovered bool
	// Alerts counts the alerts queued because the check recovered.
	Alerts int
}

// RecordUptimeResult stores a result and counts it against the check's thresholds. A result
// that takes the check down or keeps it down is queued as an issue event, in the same
// transaction, so a failure is never counted without its issue being raised. One that brings
// the check back resolves that issue and alerts whoever is alerted about it. A certificate
// that expires within certWarning raises a warning issue once, resolved when it is renewed.
func (s *Store) RecordUptimeResult(ctx context.Context, checkID int64, r uptime.Result, certWarning time.Duration) (UptimeRecorded, error) {
	var out UptimeRecorded
	err := s.tx(ctx, func(q *queries) error {
		out = UptimeRecorded{}
		c, st, err := q.lockUptimeCheck(ctx, checkID)
		if err != nil {
			return ignoreNotFound(err)
		}
		at := db.Millis(r.At)
		if _, err := q.exec(ctx, `
			INSERT INTO uptime_results (check_id, checked_at, ok, status_code, duration_ms, reason, detail, trace_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			c.ID, at, r.OK, sql.NullInt64{Int64: int64(r.StatusCode), Valid: r.StatusCode > 0}, r.Duration.Milliseconds(),
			nullString(string(r.Reason)), nullString(r.Detail), nullString(r.TraceID)); err != nil {
			return err
		}
		failed, okDuration := 1, int64(0)
		if r.OK {
			failed, okDuration = 0, r.Duration.Milliseconds()
		}
		hour := r.At.UTC().Truncate(time.Hour)
		if _, err := q.exec(ctx, `
			INSERT INTO uptime_hours (check_id, hour, checks, failures, duration_ms) VALUES (?, ?, 1, ?, ?)
			ON CONFLICT (check_id, hour) DO UPDATE SET checks = uptime_hours.checks + 1,
				failures = uptime_hours.failures + excluded.failures,
				duration_ms = uptime_hours.duration_ms + excluded.duration_ms`,
			c.ID, db.Millis(hour), failed, okDuration); err != nil {
			return err
		}

		next, raise, recovered := c.Count(st.Health, !r.OK)
		since := st.Since
		if next.Failures == 1 || next.OKs == 1 {
			since = sql.NullInt64{Int64: at, Valid: true}
		}
		out.Down = st.State != monitor.Failing && next.State == monitor.Failing
		out.Recovered = recovered
		switch {
		case out.Down:
			if _, err := q.exec(ctx, `INSERT INTO uptime_downtimes (check_id, started_at, reason) VALUES (?, ?, ?)`,
				c.ID, since.Int64, string(r.Reason)); err != nil {
				return err
			}
		case recovered:
			if _, err := q.exec(ctx, `UPDATE uptime_downtimes SET ended_at = ? WHERE check_id = ? AND ended_at IS NULL`,
				since.Int64, c.ID); err != nil {
				return err
			}
		}
		cert := st.CertExpiresAt
		if !r.CertExpiresAt.IsZero() {
			cert = sql.NullInt64{Int64: db.Millis(r.CertExpiresAt), Valid: true}
		}
		if _, err := q.exec(ctx, `
			UPDATE uptime_checks SET state = ?, failures = ?, oks = ?, streak_since = ?, last_checked_at = ?,
				cert_expires_at = ?
			WHERE id = ?`, string(next.State), next.Failures, next.OKs, since, at, cert, c.ID); err != nil {
			return err
		}
		if raise {
			id := monitor.NewCheckInID()
			if err := q.queueEvent(ctx, c.ProjectID, id, c.Event(id, r), s.now()); err != nil {
				return err
			}
			out.Queued = true
		}
		if recovered {
			issueID, err := q.resolveRaised(ctx, c.ProjectID, c.Event("", r))
			if err != nil {
				return err
			}
			if issueID > 0 && !c.Muted {
				if out.Alerts, err = q.enqueueAlerts(ctx, []alertTrigger{{issueID, c.ProjectID, AlertRecovered}}); err != nil {
					return err
				}
			}
		}
		queued, err := q.warnCertificate(ctx, c, st.CertExpiresAt, r, certWarning)
		out.Queued = out.Queued || queued
		return err
	})
	return out, err
}

// warnCertificate raises a warning when the certificate a result saw is the first to expire
// within warning, and resolves the warning once a certificate further off replaces it.
func (q *queries) warnCertificate(ctx context.Context, c uptime.Check, before sql.NullInt64, r uptime.Result, warning time.Duration) (bool, error) {
	if r.CertExpiresAt.IsZero() || warning <= 0 {
		return false, nil
	}
	now := q.now()
	soon := func(ms int64) bool { return db.FromMillis(ms).Sub(now) <= warning }
	warned := before.Valid && soon(before.Int64)
	switch {
	case soon(db.Millis(r.CertExpiresAt)) && !warned && !c.Muted:
		id := monitor.NewCheckInID()
		return true, q.queueEvent(ctx, c.ProjectID, id, c.CertEvent(id, r.CertExpiresAt, now), now)
	case !soon(db.Millis(r.CertExpiresAt)) && warned:
		_, err := q.resolveRaised(ctx, c.ProjectID, c.CertEvent("", r.CertExpiresAt, now))
		return false, err
	}
	return false, nil
}

// resolveRaised resolves the open issue that events like e, which Tracelet raised itself,
// group into. It returns the issue's id, or 0 when there was no open one.
func (q *queries) resolveRaised(ctx context.Context, projectID int64, e *event.Event) (int64, error) {
	var id int64
	err := q.writeRow(ctx, `SELECT issue_id FROM issue_hashes WHERE project_id = ? AND hash = ?`,
		projectID, grouping.Group(e).Hash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	now := q.nowMillis()
	res, err := q.exec(ctx, `
		UPDATE issues SET status = ?, resolved_at = ?, resolved_in_release = NULL, resolved_in_next_release = FALSE,
			regressed_at = NULL, updated_at = ?, `+clearSnooze+`
		WHERE id = ? AND status = ?`, IssueResolved, now, now, id, IssueUnresolved)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return 0, err
	}
	return id, nil
}

// UptimeRow is a check with its state and latest results, newest first.
type UptimeRow struct {
	Check  uptime.Check
	State  UptimeState
	Recent []UptimeResult
}

// UptimeResult is one stored result of a check.
type UptimeResult struct {
	ID         int64
	CheckedAt  int64
	OK         bool
	StatusCode sql.NullInt64
	DurationMS int64
	Reason     string
	Detail     string
	TraceID    string
}

const uptimeResultColumns = `id, checked_at, ok, status_code, duration_ms, COALESCE(reason, ''), COALESCE(detail, ''),
	COALESCE(trace_id, '')`

func scanUptimeResult(row scanner) (UptimeResult, error) {
	var r UptimeResult
	err := row.Scan(&r.ID, &r.CheckedAt, &r.OK, &r.StatusCode, &r.DurationMS, &r.Reason, &r.Detail, &r.TraceID)
	return r, err
}

// UptimeFilter narrows a list of checks.
type UptimeFilter struct {
	ProjectIDs   []int64
	Environments []string
	// Recent is how many of each check's latest results to include.
	Recent int
}

// ListUptimeChecks returns the checks of the filter's projects, down ones first.
func (s *Store) ListUptimeChecks(ctx context.Context, f UptimeFilter) ([]UptimeRow, error) {
	if len(f.ProjectIDs) == 0 {
		return nil, nil
	}
	var args []any
	for _, id := range f.ProjectIDs {
		args = append(args, id)
	}
	where := `project_id IN (` + placeholders(len(f.ProjectIDs)) + `)`
	if len(f.Environments) > 0 {
		where += ` AND environment IN (` + placeholders(len(f.Environments)) + `)`
		for _, e := range f.Environments {
			args = append(args, e)
		}
	}
	rows, err := s.query(ctx, `SELECT `+uptimeColumns+`, `+uptimeStateColumns+` FROM uptime_checks WHERE `+where+`
		ORDER BY CASE WHEN paused THEN 3 WHEN state = 'failing' THEN 0 WHEN state = 'pending' THEN 2 ELSE 1 END,
			name, id`, args...)
	if err != nil {
		return nil, err
	}
	var out []UptimeRow
	err = func() error {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var (
				r     UptimeRow
				state string
			)
			if r.Check, err = scanUptimeCheck(rows, r.State.dest(&state)...); err != nil {
				return err
			}
			r.State.State = monitor.State(state)
			out = append(out, r)
		}
		return rows.Err()
	}()
	if err != nil || f.Recent <= 0 {
		return out, err
	}
	for i := range out {
		if out[i].Recent, err = s.UptimeResults(ctx, out[i].Check.ID, false, 0, f.Recent); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// GetUptimeCheck returns a check of one of projectIDs with its state.
func (s *Store) GetUptimeCheck(ctx context.Context, projectIDs []int64, id int64) (UptimeRow, error) {
	var (
		r     UptimeRow
		state string
		err   error
	)
	r.Check, err = scanUptimeCheck(s.queryRow(ctx, `SELECT `+uptimeColumns+`, `+uptimeStateColumns+`
		FROM uptime_checks WHERE id = ?`, id), r.State.dest(&state)...)
	if err != nil {
		return r, err
	}
	if !containsID(projectIDs, r.Check.ProjectID) {
		return r, ErrNotFound
	}
	r.State.State = monitor.State(state)
	return r, nil
}

// UptimeResults returns a check's results, newest first, only failed ones when failed is set,
// skipping the first offset.
func (s *Store) UptimeResults(ctx context.Context, checkID int64, failed bool, offset, limit int) ([]UptimeResult, error) {
	query := `SELECT ` + uptimeResultColumns + ` FROM uptime_results WHERE check_id = ?`
	if failed {
		query += ` AND NOT ok`
	}
	query += ` ORDER BY checked_at DESC, id DESC LIMIT ? OFFSET ?`
	rows, err := s.query(ctx, query, checkID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var results []UptimeResult
	for rows.Next() {
		r, err := scanUptimeResult(rows)
		if err != nil {
			return nil, err
		}
		results = append(results, r)
	}
	return results, rows.Err()
}

// CountUptimeResults counts a check's kept results, or only its failures.
func (s *Store) CountUptimeResults(ctx context.Context, checkID int64, failed bool) (int64, error) {
	query := `SELECT COUNT(*) FROM uptime_results WHERE check_id = ?`
	if failed {
		query += ` AND NOT ok`
	}
	var n int64
	err := s.queryRow(ctx, query, checkID).Scan(&n)
	return n, err
}

// UptimeCount counts a check's results over a time. DurationMS adds up the response times of
// the checks that passed; a failed one, such as a timeout, has no response time to count.
type UptimeCount struct {
	Checks     int64
	Failures   int64
	DurationMS int64
}

// AvgMS is the average response time of the checks that passed, 0 without any.
func (c UptimeCount) AvgMS() int64 {
	if ok := c.Checks - c.Failures; ok > 0 {
		return c.DurationMS / ok
	}
	return 0
}

// UptimeCounts counts the results of each of checkIDs since the start of since's hour.
func (s *Store) UptimeCounts(ctx context.Context, checkIDs []int64, since time.Time) (map[int64]UptimeCount, error) {
	out := map[int64]UptimeCount{}
	if len(checkIDs) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(checkIDs)+1)
	for _, id := range checkIDs {
		args = append(args, id)
	}
	args = append(args, db.Millis(since.UTC().Truncate(time.Hour)))
	rows, err := s.query(ctx, `
		SELECT check_id, SUM(checks), SUM(failures), CAST(SUM(duration_ms) AS BIGINT) FROM uptime_hours
		WHERE check_id IN (`+placeholders(len(checkIDs))+`) AND hour >= ? GROUP BY check_id`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			id int64
			c  UptimeCount
		)
		if err := rows.Scan(&id, &c.Checks, &c.Failures, &c.DurationMS); err != nil {
			return nil, err
		}
		out[id] = c
	}
	return out, rows.Err()
}

// UptimeBucket counts a check's results in one bucket of a series.
type UptimeBucket struct {
	Start int64
	UptimeCount
}

// UptimeSeries counts a check's results since since in buckets of size, oldest first, leaving
// out buckets without results. Buckets of whole hours are read from the hourly counts.
func (s *Store) UptimeSeries(ctx context.Context, checkID int64, since time.Time, size time.Duration) ([]UptimeBucket, error) {
	ms := size.Milliseconds()
	query := `SELECT (checked_at / ?) * ?, COUNT(*), SUM(CASE WHEN ok THEN 0 ELSE 1 END), CAST(SUM(CASE WHEN ok THEN duration_ms ELSE 0 END) AS BIGINT)
		FROM uptime_results WHERE check_id = ? AND checked_at >= ? GROUP BY 1 ORDER BY 1`
	if size%time.Hour == 0 {
		since = since.UTC().Truncate(time.Hour)
		query = `SELECT (hour / ?) * ?, SUM(checks), SUM(failures), CAST(SUM(duration_ms) AS BIGINT)
			FROM uptime_hours WHERE check_id = ? AND hour >= ? GROUP BY 1 ORDER BY 1`
	}
	rows, err := s.query(ctx, query, ms, ms, checkID, db.Millis(since))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []UptimeBucket
	for rows.Next() {
		var b UptimeBucket
		if err := rows.Scan(&b.Start, &b.Checks, &b.Failures, &b.DurationMS); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// Downtime is a time a check was down. EndedAt is unset while it still is.
type Downtime struct {
	StartedAt int64
	EndedAt   sql.NullInt64
	Reason    string
}

// UptimeDowntimes returns the times a check was down since since, newest first.
func (s *Store) UptimeDowntimes(ctx context.Context, checkID int64, since time.Time) ([]Downtime, error) {
	rows, err := s.query(ctx, `
		SELECT started_at, ended_at, reason FROM uptime_downtimes
		WHERE check_id = ? AND (ended_at IS NULL OR ended_at >= ?) ORDER BY started_at DESC`, checkID, db.Millis(since))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Downtime
	for rows.Next() {
		var d Downtime
		if err := rows.Scan(&d.StartedAt, &d.EndedAt, &d.Reason); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// PurgeUptime deletes results, hourly counts and ended downtimes older than before.
func (s *Store) PurgeUptime(ctx context.Context, before time.Time) (int64, error) {
	cutoff := db.Millis(before)
	var total int64
	for _, query := range []string{
		`DELETE FROM uptime_results WHERE id IN (SELECT id FROM uptime_results WHERE checked_at < ? LIMIT ?)`,
		`DELETE FROM uptime_downtimes WHERE id IN (SELECT id FROM uptime_downtimes WHERE ended_at < ? LIMIT ?)`,
	} {
		n, err := s.deleteChunks(ctx, query, cutoff)
		total += n
		if err != nil {
			return total, err
		}
	}
	_, err := s.exec(ctx, `DELETE FROM uptime_hours WHERE hour < ?`, db.Millis(before.UTC().Truncate(time.Hour)))
	return total, err
}
