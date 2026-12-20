package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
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
	where, args := issueConditions(f)
	if f.Status != "" {
		where = append(where, "i.status = ?")
		args = append(args, f.Status)
	}
	if f.Cursor != "" {
		value, id, err := decodeCursor(f.Sort, f.Cursor)
		if err != nil {
			return IssuePage{}, err
		}
		where = append(where, "(i."+column+" < ? OR (i."+column+" = ? AND i.id < ?))")
		args = append(args, value, value, id)
	}
	rows, err := q.query(ctx, `
		SELECT `+prefixColumns("i.", issueColumns)+`
		FROM issues i JOIN projects p ON p.id = i.project_id
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY i.`+column+` DESC, i.id DESC
		LIMIT ?`, append(args, f.Limit+1)...)
	if err != nil {
		return IssuePage{}, err
	}
	defer func() { _ = rows.Close() }()
	var page IssuePage
	for rows.Next() {
		i, err := scanIssue(rows)
		if err != nil {
			return IssuePage{}, err
		}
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

// issueConditions selects the filter's issues by organization, project, priority, level and text,
// leaving the status and paging to the caller.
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
		return i.TimesSeen
	case SortUsers:
		return i.UsersSeen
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
	Priority          IssuePriority
}

// UpdateIssues changes the organization's issues among ids and returns how many it changed;
// ids of other organizations are left alone.
func (q *queries) UpdateIssues(ctx context.Context, orgID int64, ids []int64, c IssueChange) (int64, error) {
	if len(ids) == 0 || (c.Status == "" && c.Priority == "") {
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
			c.ResolvedInRelease = ""
		}
		set = append(set, "status = ?", "resolved_at = ?", "resolved_in_release = ?", "regressed_at = NULL")
		args = append(args, c.Status, resolvedAt, nullString(c.ResolvedInRelease))
	}
	if c.Priority != "" {
		set = append(set, "priority = ?")
		args = append(args, c.Priority)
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
