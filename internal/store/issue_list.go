package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/db"
)

type IssueSort string

const (
	SortLastSeen  IssueSort = "last_seen"
	SortFirstSeen IssueSort = "first_seen"
	SortEvents    IssueSort = "events"
	SortUsers     IssueSort = "users"
)

var issueSortColumns = map[IssueSort]string{
	SortLastSeen:  "last_seen_at",
	SortFirstSeen: "first_seen_at",
	SortEvents:    "times_seen",
	SortUsers:     "users_seen",
}

func (s IssueSort) Valid() bool { _, ok := issueSortColumns[s]; return ok }

// ErrBadCursor is returned for a cursor that no earlier page handed out for the same sort.
var ErrBadCursor = errors.New("invalid cursor")

// IssueFilter selects an organization's issues for one page of a list.
type IssueFilter struct {
	OrganizationID int64
	// ProjectIDs limits the list to these projects; empty means all of them.
	ProjectIDs []int64
	// Status limits the list to one status; empty means any.
	Status IssueStatus
	// Priorities limits the list to issues of these priorities; empty means any.
	Priorities []IssuePriority
	// Levels limits the list to issues at these levels; empty means any.
	Levels []string
	// AssigneeID limits the list to issues of this member; Unassigned to issues of nobody.
	AssigneeID int64
	Unassigned bool
	// Environments and Releases limit the list to issues seen in any of them; empty means any.
	Environments []string
	Releases     []string
	// FirstRelease limits the list to issues first seen in this release; empty means any.
	FirstRelease string
	// Since, when set, limits the list to issues seen from then on, and counts their events
	// and users from then on. It should fall on an hour, as events are counted by the hour.
	Since time.Time
	// Query matches title or culprit, ignoring case.
	Query string
	Sort  IssueSort
	// Cursor is the NextCursor of the previous page; empty for the first.
	Cursor string
	Limit  int
}

type IssuePage struct {
	Issues []Issue
	// NextCursor fetches the following page; empty on the last.
	NextCursor string
}

// ListIssues returns a page of issues, highest first by the filter's sort.
func (q *queries) ListIssues(ctx context.Context, f IssueFilter) (IssuePage, error) {
	if f.Sort == "" {
		f.Sort = SortLastSeen
	}
	column, ok := issueSortColumns[f.Sort]
	if !ok {
		return IssuePage{}, fmt.Errorf("unknown sort %q", f.Sort)
	}
	events, users, countArgs := periodCounts(f.Since)
	sortExpr, sortArgs := "i."+column, []any(nil)
	switch f.Sort {
	case SortEvents:
		sortExpr, sortArgs = events, slices.Clone(countArgs[:len(countArgs)/2])
	case SortUsers:
		sortExpr, sortArgs = users, slices.Clone(countArgs[len(countArgs)/2:])
	}
	where, whereArgs := issueConditions(f)
	if f.Status != "" {
		where = append(where, "i.status = ?")
		whereArgs = append(whereArgs, f.Status)
	}
	if f.Cursor != "" {
		value, id, err := decodeCursor(f.Sort, f.Cursor)
		if err != nil {
			return IssuePage{}, err
		}
		where = append(where, "("+sortExpr+" < ? OR ("+sortExpr+" = ? AND i.id < ?))")
		whereArgs = slices.Concat(whereArgs, sortArgs, []any{value}, sortArgs, []any{value, id})
	}
	// Arguments follow the placeholders: the counted columns, the conditions, the order.
	args := slices.Concat(countArgs, whereArgs, sortArgs, []any{f.Limit + 1})
	rows, err := q.query(ctx, `
		SELECT `+prefixColumns("i.", issueColumns)+`, `+events+`, `+users+`
		FROM issues i JOIN projects p ON p.id = i.project_id
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY `+sortExpr+` DESC, i.id DESC
		LIMIT ?`, args...)
	if err != nil {
		return IssuePage{}, err
	}
	defer func() { _ = rows.Close() }()
	var page IssuePage
	for rows.Next() {
		var periodEvents, periodUsers int64
		i, err := scanIssue(withExtra{rows, []any{&periodEvents, &periodUsers}})
		if err != nil {
			return IssuePage{}, err
		}
		i.PeriodEvents, i.PeriodUsers = periodEvents, periodUsers
		page.Issues = append(page.Issues, i)
	}
	if err := rows.Err(); err != nil {
		return IssuePage{}, err
	}
	if len(page.Issues) > f.Limit {
		page.Issues = page.Issues[:f.Limit]
		last := page.Issues[f.Limit-1]
		page.NextCursor = encodeCursor(f.Sort, sortValue(last, f.Sort), last.ID)
	}
	return page, nil
}

// periodCounts are expressions counting an issue's events and users from since on, with their
// arguments in order; without since, they are the issue's totals.
func periodCounts(since time.Time) (events, users string, args []any) {
	if since.IsZero() {
		return "i.times_seen", "i.users_seen", nil
	}
	return "(SELECT COALESCE(SUM(h.count), 0) FROM issue_hourly h WHERE h.issue_id = i.id AND h.hour >= ?)",
		// A user last seen since then was seen since then, so this count is exact.
		"(SELECT count(*) FROM issue_users u WHERE u.issue_id = i.id AND u.last_seen_at >= ?)",
		[]any{db.Millis(since), db.Millis(since)}
}

// withExtra scans a row's columns past those of an issue into extra.
type withExtra struct {
	row   interface{ Scan(...any) error }
	extra []any
}

func (w withExtra) Scan(dest ...any) error { return w.row.Scan(append(dest, w.extra...)...) }

// issueConditions selects the filter's issues by organization, project, priority, level,
// environment, release, time and text, leaving the status and paging to the caller.
func issueConditions(f IssueFilter) ([]string, []any) {
	where := []string{"p.organization_id = ?"}
	args := []any{f.OrganizationID}
	if len(f.ProjectIDs) > 0 {
		where = append(where, "i.project_id IN ("+placeholders(len(f.ProjectIDs))+")")
		for _, id := range f.ProjectIDs {
			args = append(args, id)
		}
	}
	if len(f.Priorities) > 0 {
		where = append(where, "i.priority IN ("+placeholders(len(f.Priorities))+")")
		for _, p := range f.Priorities {
			args = append(args, p)
		}
	}
	if len(f.Levels) > 0 {
		where = append(where, "i.level IN ("+placeholders(len(f.Levels))+")")
		for _, l := range f.Levels {
			args = append(args, l)
		}
	}
	if f.FirstRelease != "" {
		where = append(where, "i.first_release = ?")
		args = append(args, f.FirstRelease)
	}
	switch {
	case f.Unassigned:
		where = append(where, "i.assignee_id IS NULL")
	case f.AssigneeID != 0:
		where = append(where, "i.assignee_id = ?")
		args = append(args, f.AssigneeID)
	}
	for _, values := range []struct {
		table, column string
		in            []string
	}{{"issue_environments", "environment", f.Environments}, {"issue_releases", "release", f.Releases}} {
		if len(values.in) == 0 {
			continue
		}
		// With a period, the issue must have been seen there within it, not just at some time.
		cond := "x." + values.column + " IN (" + placeholders(len(values.in)) + ")"
		for _, v := range values.in {
			args = append(args, v)
		}
		if !f.Since.IsZero() {
			cond += " AND x.last_seen_at >= ?"
			args = append(args, db.Millis(f.Since))
		}
		// Correlated, so each issue is checked by its own rows rather than collecting every
		// issue in the instance seen there.
		where = append(where, "EXISTS (SELECT 1 FROM "+values.table+" x WHERE x.issue_id = i.id AND "+cond+")")
	}
	if !f.Since.IsZero() {
		where = append(where, "i.last_seen_at >= ?")
		args = append(args, db.Millis(f.Since))
	}
	if text := strings.TrimSpace(f.Query); text != "" {
		pattern := "%" + likeEscaper.Replace(strings.ToLower(text)) + "%"
		where = append(where, `(lower(i.title) LIKE ? ESCAPE '\' OR lower(i.culprit) LIKE ? ESCAPE '\')`)
		args = append(args, pattern, pattern)
	}
	return where, args
}

// CountIssues counts the filter's issues by status, whatever status the filter asks for, so a
// list can show how many each of its tabs holds.
func (q *queries) CountIssues(ctx context.Context, f IssueFilter) (map[IssueStatus]int64, error) {
	where, args := issueConditions(f)
	rows, err := q.query(ctx, `
		SELECT i.status, count(*) FROM issues i JOIN projects p ON p.id = i.project_id
		WHERE `+strings.Join(where, " AND ")+` GROUP BY i.status`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[IssueStatus]int64{}
	for rows.Next() {
		var (
			status IssueStatus
			n      int64
		)
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		out[status] = n
	}
	return out, rows.Err()
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func prefixColumns(prefix, columns string) string {
	parts := strings.Split(columns, ",")
	for i, c := range parts {
		parts[i] = prefix + strings.TrimSpace(c)
	}
	return strings.Join(parts, ", ")
}

func sortValue(i Issue, s IssueSort) int64 {
	switch s {
	case SortFirstSeen:
		return db.Millis(i.FirstSeenAt)
	case SortEvents:
		return i.PeriodEvents
	case SortUsers:
		return i.PeriodUsers
	}
	return db.Millis(i.LastSeenAt)
}

// Cursors name the sort they belong to, so one from another sort is refused rather than
// silently skipping issues.
func encodeCursor(s IssueSort, value, id int64) string {
	return base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil, "%s:%d:%d", s, value, id))
}

func decodeCursor(s IssueSort, cursor string) (value, id int64, err error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, 0, ErrBadCursor
	}
	var sort string
	if _, err := fmt.Sscanf(strings.ReplaceAll(string(raw), ":", " "), "%s %d %d", &sort, &value, &id); err != nil || IssueSort(sort) != s {
		return 0, 0, ErrBadCursor
	}
	return value, id, nil
}

// IssueInOrganization returns an issue if it belongs to one of the organization's projects.
func (q *queries) IssueInOrganization(ctx context.Context, orgID, id int64) (Issue, error) {
	i, err := scanIssue(q.queryRow(ctx, `
		SELECT `+prefixColumns("i.", issueColumns)+`
		FROM issues i JOIN projects p ON p.id = i.project_id
		WHERE p.organization_id = ? AND i.id = ?`, orgID, id))
	return i, notFound(err)
}

// IssuesHourly returns the hourly counts of each issue from since on.
func (q *queries) IssuesHourly(ctx context.Context, ids []int64, since time.Time) (map[int64][]HourlyCount, error) {
	out := map[int64][]HourlyCount{}
	if len(ids) == 0 {
		return out, nil
	}
	args := []any{db.Millis(since)}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := q.query(ctx, `
		SELECT issue_id, hour, count FROM issue_hourly
		WHERE hour >= ? AND issue_id IN (`+placeholders(len(ids))+`) ORDER BY issue_id, hour`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var issueID, hour, count int64
		if err := rows.Scan(&issueID, &hour, &count); err != nil {
			return nil, err
		}
		out[issueID] = append(out[issueID], HourlyCount{Hour: db.FromMillis(hour), Count: count})
	}
	return out, rows.Err()
}

// IssueChange is what UpdateIssues changes; empty fields are left as they are.
type IssueChange struct {
	Status IssueStatus
	// ResolvedInRelease applies only to resolving: events from releases older than it do not
	// reopen the issue.
	ResolvedInRelease string
	// ResolvedInNextRelease applies only to resolving: events from releases seen before do not
	// reopen the issue.
	ResolvedInNextRelease bool
	// Snooze applies only to ignoring; without it the issues stay ignored until reopened.
	Snooze   Snooze
	Priority IssuePriority
	// Assign sets the assignee to AssigneeID, or to nobody when that is 0.
	Assign     bool
	AssigneeID int64
}

// Snooze ends an ignore at a time, or after this many more events or users; zero fields are
// not set.
type Snooze struct {
	Until  time.Time
	Events int64
	Users  int64
}

const clearSnooze = `snooze_until = NULL, snooze_until_events = NULL, snooze_until_users = NULL`

// UpdateIssues changes the organization's issues among ids and returns how many it changed;
// ids of other organizations are left alone.
func (q *queries) UpdateIssues(ctx context.Context, orgID int64, ids []int64, c IssueChange) (int64, error) {
	if len(ids) == 0 || (c.Status == "" && c.Priority == "" && !c.Assign) {
		return 0, nil
	}
	now := q.nowMillis()
	set := []string{"updated_at = ?"}
	args := []any{now}
	if c.Status != "" {
		var resolvedAt sql.NullInt64
		if c.Status == IssueResolved {
			resolvedAt = sql.NullInt64{Int64: now, Valid: true}
		} else {
			c.ResolvedInRelease, c.ResolvedInNextRelease = "", false
		}
		set = append(set, "status = ?", "resolved_at = ?", "resolved_in_release = ?", "resolved_in_next_release = ?",
			"regressed_at = NULL")
		args = append(args, c.Status, resolvedAt, nullString(c.ResolvedInRelease), c.ResolvedInNextRelease)
		if c.Status != IssueIgnored {
			set = append(set, clearSnooze)
		} else {
			// Counts are kept as totals to reach, so arriving events compare without a lookup.
			set = append(set, "snooze_until = ?", "snooze_until_events = times_seen + ?", "snooze_until_users = users_seen + ?")
			var until sql.NullInt64
			if !c.Snooze.Until.IsZero() {
				until = sql.NullInt64{Int64: db.Millis(c.Snooze.Until), Valid: true}
			}
			args = append(args, until, nullPositive(c.Snooze.Events), nullPositive(c.Snooze.Users))
		}
	}
	if c.Priority != "" {
		set = append(set, "priority = ?")
		args = append(args, c.Priority)
	}
	if c.Assign {
		set = append(set, "assignee_id = ?")
		args = append(args, nullPositive(c.AssigneeID))
	}
	args = append(args, orgID)
	for _, id := range ids {
		args = append(args, id)
	}
	res, err := q.exec(ctx, `
		UPDATE issues SET `+strings.Join(set, ", ")+`
		WHERE project_id IN (SELECT id FROM projects WHERE organization_id = ?)
		AND id IN (`+placeholders(len(ids))+`)`, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func nullPositive(n int64) sql.NullInt64 { return sql.NullInt64{Int64: n, Valid: n > 0} }

// WakeSnoozed brings back the ignored issues whose snooze time has passed and returns how many.
func (q *queries) WakeSnoozed(ctx context.Context) (int64, error) {
	now := q.nowMillis()
	res, err := q.exec(ctx, `
		UPDATE issues SET status = 'unresolved', updated_at = ?, `+clearSnooze+`
		WHERE snooze_until IS NOT NULL AND snooze_until <= ? AND status = 'ignored'`, now, now)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// EventSummary is an event row without its payload, for lists.
type EventSummary struct {
	ID          int64
	EventID     string
	Timestamp   time.Time
	ReceivedAt  time.Time
	Level       string
	Title       string
	Release     string
	Environment string
}

// IssueEventsPage lists an issue's events newest first, starting below the event row before;
// before is 0 for the newest.
func (q *queries) IssueEventsPage(ctx context.Context, issueID, before int64, limit int) ([]EventSummary, error) {
	query := `SELECT id, event_id, timestamp, received_at, level, title, release, environment FROM events WHERE issue_id = ?`
	args := []any{issueID}
	if before > 0 {
		query += ` AND id < ?`
		args = append(args, before)
	}
	rows, err := q.query(ctx, query+` ORDER BY id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []EventSummary
	for rows.Next() {
		var (
			e                    EventSummary
			ts, received         int64
			release, environment sql.NullString
		)
		if err := rows.Scan(&e.ID, &e.EventID, &ts, &received, &e.Level, &e.Title, &release, &environment); err != nil {
			return nil, err
		}
		e.Timestamp, e.ReceivedAt = db.FromMillis(ts), db.FromMillis(received)
		e.Release, e.Environment = release.String, environment.String
		out = append(out, e)
	}
	return out, rows.Err()
}

// IssueEvent is one of an issue's events with the IDs of its neighbours, empty at the ends,
// and where it stands among the issue's stored events: Position of Total, oldest first.
type IssueEvent struct {
	StoredEvent
	Older    string
	Newer    string
	Position int64
	Total    int64
}

const (
	LatestEvent = "latest"
	OldestEvent = "oldest"
)

// EventOfIssue returns the issue's event with the given event ID, or its LatestEvent or
// OldestEvent.
func (q *queries) EventOfIssue(ctx context.Context, issueID int64, eventID string) (IssueEvent, error) {
	query := `SELECT ` + eventColumns + ` FROM events WHERE issue_id = ?`
	args := []any{issueID}
	switch eventID {
	case LatestEvent:
		query += ` ORDER BY id DESC LIMIT 1`
	case OldestEvent:
		query += ` ORDER BY id LIMIT 1`
	default:
		query += ` AND event_id = ?`
		args = append(args, eventID)
	}
	e, err := scanEvent(q.queryRow(ctx, query, args...))
	if err != nil {
		return IssueEvent{}, notFound(err)
	}
	out := IssueEvent{StoredEvent: e}
	err = q.queryRow(ctx, `
		SELECT count(*), COALESCE(sum(CASE WHEN id <= ? THEN 1 ELSE 0 END), 0) FROM events WHERE issue_id = ?`,
		e.ID, issueID).Scan(&out.Total, &out.Position)
	if err != nil {
		return IssueEvent{}, err
	}
	for _, n := range []struct {
		dest  *string
		query string
	}{
		{&out.Older, `SELECT event_id FROM events WHERE issue_id = ? AND id < ? ORDER BY id DESC LIMIT 1`},
		{&out.Newer, `SELECT event_id FROM events WHERE issue_id = ? AND id > ? ORDER BY id LIMIT 1`},
	} {
		err := q.queryRow(ctx, n.query, issueID, e.ID).Scan(n.dest)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return IssueEvent{}, err
		}
	}
	return out, nil
}

type Release struct {
	Version     string
	FirstSeenAt time.Time
	LastSeenAt  time.Time
}

// Releases lists a project's releases, newest first.
func (q *queries) Releases(ctx context.Context, projectID int64, limit int) ([]Release, error) {
	rows, err := q.query(ctx, `
		SELECT version, first_seen_at, last_seen_at FROM releases
		WHERE project_id = ? ORDER BY first_seen_at DESC, id DESC LIMIT ?`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Release
	for rows.Next() {
		var (
			r           Release
			first, last int64
		)
		if err := rows.Scan(&r.Version, &first, &last); err != nil {
			return nil, err
		}
		r.FirstSeenAt, r.LastSeenAt = db.FromMillis(first), db.FromMillis(last)
		out = append(out, r)
	}
	return out, rows.Err()
}

// Environments names the environments of the organization's projects among projectIDs (all
// of them if empty), most recently seen first.
func (q *queries) Environments(ctx context.Context, orgID int64, projectIDs []int64) ([]string, error) {
	where, args := projectScope(orgID, projectIDs)
	rows, err := q.query(ctx, `
		SELECT e.name FROM environments e JOIN projects p ON p.id = e.project_id
		WHERE `+where+`
		GROUP BY e.name ORDER BY MAX(e.last_seen_at) DESC, e.name`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// OrganizationReleases lists the releases of the organization's projects among projectIDs
// (all of them if empty), newest first; query, if given, must appear in the version. A
// version several projects share is listed once.
func (q *queries) OrganizationReleases(ctx context.Context, orgID int64, projectIDs []int64, query string, limit int) ([]Release, error) {
	where, args := projectScope(orgID, projectIDs)
	if text := strings.TrimSpace(query); text != "" {
		where += ` AND lower(r.version) LIKE ? ESCAPE '\'`
		args = append(args, "%"+likeEscaper.Replace(strings.ToLower(text))+"%")
	}
	rows, err := q.query(ctx, `
		SELECT r.version, MIN(r.first_seen_at), MAX(r.last_seen_at)
		FROM releases r JOIN projects p ON p.id = r.project_id
		WHERE `+where+`
		GROUP BY r.version ORDER BY MIN(r.first_seen_at) DESC, r.version LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Release
	for rows.Next() {
		var (
			r           Release
			first, last int64
		)
		if err := rows.Scan(&r.Version, &first, &last); err != nil {
			return nil, err
		}
		r.FirstSeenAt, r.LastSeenAt = db.FromMillis(first), db.FromMillis(last)
		out = append(out, r)
	}
	return out, rows.Err()
}

func projectScope(orgID int64, projectIDs []int64) (string, []any) {
	where, args := "p.organization_id = ?", []any{orgID}
	if len(projectIDs) > 0 {
		where += " AND p.id IN (" + placeholders(len(projectIDs)) + ")"
		for _, id := range projectIDs {
			args = append(args, id)
		}
	}
	return where, args
}
