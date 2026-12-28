package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
)

// SummaryStatus is where a member's weekly summary is: waiting to be sent, sent, skipped because
// there was nothing to say or the member turned it off, or failed for good.
type SummaryStatus string

const (
	SummaryPending SummaryStatus = "pending"
	SummarySent    SummaryStatus = "sent"
	SummarySkipped SummaryStatus = "skipped"
	SummaryFailed  SummaryStatus = "failed"
)

// SummaryJob is one member's summary of one week, claimed for sending.
type SummaryJob struct {
	ID             int64
	OrganizationID int64
	UserID         int64
	WeekEnd        time.Time
	Attempts       int
}

// WeeklySummary reports whether the member gets the organization's weekly summary.
func (q *queries) WeeklySummary(ctx context.Context, orgID, userID int64) (bool, error) {
	var on bool
	err := q.queryRow(ctx, `SELECT weekly_summary FROM organization_members WHERE organization_id = ? AND user_id = ?`,
		orgID, userID).Scan(&on)
	return on, notFound(err)
}

func (q *queries) SetWeeklySummary(ctx context.Context, orgID, userID int64, on bool) error {
	return affectedOne(q.exec(ctx, `UPDATE organization_members SET weekly_summary = ? WHERE organization_id = ? AND user_id = ?`,
		on, orgID, userID))
}

// PlanWeeklySummaries queues the summary of the week ending at weekEnd for every member who gets
// it. Planning the same week again adds only members who were not planned yet.
func (q *queries) PlanWeeklySummaries(ctx context.Context, weekEnd time.Time) (int64, error) {
	now := q.nowMillis()
	res, err := q.exec(ctx, `
		INSERT INTO weekly_summaries (organization_id, user_id, week_end, status, attempts, available_at, created_at)
		SELECT organization_id, user_id, CAST(? AS BIGINT), 'pending', 0, CAST(? AS BIGINT), CAST(? AS BIGINT)
		FROM organization_members WHERE weekly_summary
		ON CONFLICT (organization_id, week_end, user_id) DO NOTHING`, db.Millis(weekEnd), now, now)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ClaimWeeklySummaries reserves up to limit due summaries until the lease runs out, so a server
// that stops while sending leaves them for another to retry.
func (s *Store) ClaimWeeklySummaries(ctx context.Context, limit int, lease time.Duration) ([]SummaryJob, error) {
	now := s.now()
	rows, err := s.db.Write.QueryContext(ctx, s.dialect.Rebind(`
		UPDATE weekly_summaries SET available_at = ?, attempts = attempts + 1
		WHERE id IN (
			SELECT id FROM weekly_summaries WHERE status = 'pending' AND available_at <= ?
			ORDER BY available_at, id LIMIT ?`+s.skipLocked()+`
		)
		RETURNING id, organization_id, user_id, week_end, attempts`),
		db.Millis(now.Add(lease)), db.Millis(now), limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []SummaryJob
	for rows.Next() {
		var (
			j       SummaryJob
			weekEnd int64
		)
		if err := rows.Scan(&j.ID, &j.OrganizationID, &j.UserID, &weekEnd, &j.Attempts); err != nil {
			return nil, err
		}
		j.WeekEnd = db.FromMillis(weekEnd)
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) FinishWeeklySummary(ctx context.Context, id int64, status SummaryStatus, reason string) error {
	_, err := s.exec(ctx, `UPDATE weekly_summaries SET status = ?, last_error = ?, finished_at = ? WHERE id = ?`,
		status, nullString(reason), s.nowMillis(), id)
	return err
}

func (s *Store) RetryWeeklySummary(ctx context.Context, id int64, retryAt time.Time, reason string) error {
	_, err := s.exec(ctx, `UPDATE weekly_summaries SET available_at = ?, last_error = ? WHERE id = ?`,
		db.Millis(retryAt), reason, id)
	return err
}

// PurgeWeeklySummaries forgets summaries planned before the given time. Only the current week's
// are needed, to keep from sending one twice.
func (s *Store) PurgeWeeklySummaries(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.exec(ctx, `DELETE FROM weekly_summaries WHERE status <> 'pending' AND created_at < ?`, db.Millis(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SummaryProjects are the projects whose numbers a member's summary covers: those the member can
// see. Every member sees every project of the organization today; limiting projects to teams
// would narrow this one place.
func (q *queries) SummaryProjects(ctx context.Context, orgID, _ int64) ([]Project, error) {
	return q.Projects(ctx, orgID)
}

// OrganizationName returns the slug and name of an organization.
func (q *queries) OrganizationName(ctx context.Context, orgID int64) (slug, name string, err error) {
	err = q.queryRow(ctx, `SELECT slug, name FROM organizations WHERE id = ?`, orgID).Scan(&slug, &name)
	return slug, name, notFound(err)
}

// WeekStats is how a set of projects did in one week, against the week before.
type WeekStats struct {
	Start, End  time.Time
	Events      int64
	PrevEvents  int64
	NewIssues   int64
	Regressions int64
	Resolved    int64
	Projects    []ProjectWeek
	// Top are the issues with the most events in the week, leaving out ignored ones.
	Top []SummaryIssue
	// Open are the week's new issues and regressions still unresolved, busiest first;
	// OpenTotal counts all of them.
	Open      []SummaryIssue
	OpenTotal int64
}

// ProjectWeek is one project's share of a WeekStats.
type ProjectWeek struct {
	Project
	Events     int64
	PrevEvents int64
	NewIssues  int64
}

// SummaryIssue is an issue as a summary lists it. Daily holds its events on each day of the week.
type SummaryIssue struct {
	ID        int64
	Project   Project
	Number    int64
	Title     string
	Culprit   string
	Status    IssueStatus
	New       bool
	Regressed bool
	Events    int64
	Daily     [7]int64
}

// Quiet reports whether nothing happened in the week, so there is nothing worth sending.
func (w WeekStats) Quiet() bool {
	return w.Events == 0 && w.NewIssues == 0 && w.Regressions == 0 && w.Resolved == 0
}

const summaryListSize = 5

// WeekStats counts events from issue_hourly, which keeps counts after events themselves expire.
func (q *queries) WeekStats(ctx context.Context, projects []Project, end time.Time) (WeekStats, error) {
	start := end.Add(-7 * 24 * time.Hour)
	w := WeekStats{Start: start, End: end}
	if len(projects) == 0 {
		return w, nil
	}
	byID := map[int64]*ProjectWeek{}
	scope, args := projectIDs(projects)
	for _, p := range projects {
		w.Projects = append(w.Projects, ProjectWeek{Project: p})
	}
	for i := range w.Projects {
		byID[w.Projects[i].ID] = &w.Projects[i]
	}
	s, e, prev := db.Millis(start), db.Millis(end), db.Millis(start.Add(-7*24*time.Hour))

	rows, err := q.query(ctx, `
		SELECT i.project_id,
			COALESCE(SUM(CASE WHEN h.hour >= ? THEN h.count ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN h.hour < ? THEN h.count ELSE 0 END), 0)
		FROM issue_hourly h JOIN issues i ON i.id = h.issue_id
		WHERE i.project_id IN (`+scope+`) AND h.hour >= ? AND h.hour < ?
		GROUP BY i.project_id`, append(append([]any{s, s}, args...), prev, e)...)
	if err != nil {
		return w, err
	}
	for rows.Next() {
		var id, events, before int64
		if err := rows.Scan(&id, &events, &before); err != nil {
			_ = rows.Close()
			return w, err
		}
		byID[id].Events, byID[id].PrevEvents = events, before
		w.Events += events
		w.PrevEvents += before
	}
	if err := closeRows(rows); err != nil {
		return w, err
	}

	rows, err = q.query(ctx, `
		SELECT project_id,
			COALESCE(SUM(CASE WHEN created_at >= ? AND created_at < ? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN regressed_at >= ? AND regressed_at < ? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'resolved' AND resolved_at >= ? AND resolved_at < ? THEN 1 ELSE 0 END), 0)
		FROM issues WHERE project_id IN (`+scope+`)
		GROUP BY project_id`, append([]any{s, e, s, e, s, e}, args...)...)
	if err != nil {
		return w, err
	}
	for rows.Next() {
		var id, created, regressed, resolved int64
		if err := rows.Scan(&id, &created, &regressed, &resolved); err != nil {
			_ = rows.Close()
			return w, err
		}
		byID[id].NewIssues = created
		w.NewIssues += created
		w.Regressions += regressed
		w.Resolved += resolved
	}
	if err := closeRows(rows); err != nil {
		return w, err
	}

	weekEvents := `COALESCE((SELECT SUM(h.count) FROM issue_hourly h WHERE h.issue_id = i.id AND h.hour >= ? AND h.hour < ?), 0)`
	if w.Top, err = q.summaryIssues(ctx, byID, `
		SELECT i.id, i.project_id, i.number, i.title, i.culprit, i.status, i.created_at, i.regressed_at, `+weekEvents+` AS n
		FROM issues i WHERE i.project_id IN (`+scope+`) AND i.status <> 'ignored' AND i.last_seen_at >= ?
		ORDER BY n DESC, i.id LIMIT ?`, append(append([]any{s, e}, args...), s, summaryListSize), start, end); err != nil {
		return w, err
	}
	for i := len(w.Top) - 1; i >= 0; i-- {
		if w.Top[i].Events == 0 {
			w.Top = w.Top[:i]
		}
	}

	open := `i.project_id IN (` + scope + `) AND i.status = 'unresolved' AND
		((i.created_at >= ? AND i.created_at < ?) OR (i.regressed_at >= ? AND i.regressed_at < ?))`
	openArgs := append(append([]any{}, args...), s, e, s, e)
	if err := q.queryRow(ctx, `SELECT count(*) FROM issues i WHERE `+open, openArgs...).Scan(&w.OpenTotal); err != nil {
		return w, err
	}
	if w.OpenTotal > 0 {
		w.Open, err = q.summaryIssues(ctx, byID, `
			SELECT i.id, i.project_id, i.number, i.title, i.culprit, i.status, i.created_at, i.regressed_at, `+weekEvents+` AS n
			FROM issues i WHERE `+open+`
			ORDER BY n DESC, i.id LIMIT ?`, append(append([]any{s, e}, openArgs...), summaryListSize), start, end)
	}
	return w, err
}

// AssignedIssues returns the member's unresolved issues in the projects, busiest in the week
// first, and how many there are in all.
func (q *queries) AssignedIssues(ctx context.Context, projects []Project, userID int64, end time.Time) ([]SummaryIssue, int64, error) {
	if len(projects) == 0 {
		return nil, 0, nil
	}
	start := end.Add(-7 * 24 * time.Hour)
	s, e := db.Millis(start), db.Millis(end)
	byID := map[int64]*ProjectWeek{}
	for _, p := range projects {
		byID[p.ID] = &ProjectWeek{Project: p}
	}
	scope, args := projectIDs(projects)
	where := `i.project_id IN (` + scope + `) AND i.status = 'unresolved' AND i.assignee_id = ?`
	whereArgs := append(append([]any{}, args...), userID)
	var total int64
	if err := q.queryRow(ctx, `SELECT count(*) FROM issues i WHERE `+where, whereArgs...).Scan(&total); err != nil || total == 0 {
		return nil, 0, err
	}
	list, err := q.summaryIssues(ctx, byID, `
		SELECT i.id, i.project_id, i.number, i.title, i.culprit, i.status, i.created_at, i.regressed_at,
			COALESCE((SELECT SUM(h.count) FROM issue_hourly h WHERE h.issue_id = i.id AND h.hour >= ? AND h.hour < ?), 0) AS n
		FROM issues i WHERE `+where+`
		ORDER BY n DESC, i.last_seen_at DESC, i.id LIMIT ?`, append(append([]any{s, e}, whereArgs...), summaryListSize), start, end)
	return list, total, err
}

func (q *queries) summaryIssues(ctx context.Context, projects map[int64]*ProjectWeek, query string, args []any, start, end time.Time) ([]SummaryIssue, error) {
	rows, err := q.query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	var list []SummaryIssue
	for rows.Next() {
		var (
			is        SummaryIssue
			projectID int64
			created   int64
			regressed sql.NullInt64
		)
		if err := rows.Scan(&is.ID, &projectID, &is.Number, &is.Title, &is.Culprit, &is.Status, &created, &regressed, &is.Events); err != nil {
			_ = rows.Close()
			return nil, err
		}
		is.Project = projects[projectID].Project
		s, e := db.Millis(start), db.Millis(end)
		is.New = created >= s && created < e
		is.Regressed = regressed.Valid && regressed.Int64 >= s && regressed.Int64 < e
		list = append(list, is)
	}
	if err := closeRows(rows); err != nil || len(list) == 0 {
		return list, err
	}

	ids := make([]any, len(list))
	at := map[int64]int{}
	for i, is := range list {
		ids[i] = is.ID
		at[is.ID] = i
	}
	rows, err = q.query(ctx, `
		SELECT issue_id, hour, count FROM issue_hourly
		WHERE issue_id IN (`+placeholders(len(ids))+`) AND hour >= ? AND hour < ?`,
		append(ids, db.Millis(start), db.Millis(end))...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, hour, count int64
		if err := rows.Scan(&id, &hour, &count); err != nil {
			_ = rows.Close()
			return nil, err
		}
		d := int(db.FromMillis(hour).Sub(start) / (24 * time.Hour))
		list[at[id]].Daily[min(max(d, 0), 6)] += count
	}
	return list, closeRows(rows)
}

func projectIDs(projects []Project) (string, []any) {
	args := make([]any, len(projects))
	for i, p := range projects {
		args[i] = p.ID
	}
	return placeholders(len(projects)), args
}
