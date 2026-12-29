package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/db"
)

type IssueStatus string

const (
	IssueUnresolved IssueStatus = "unresolved"
	IssueResolved   IssueStatus = "resolved"
	IssueIgnored    IssueStatus = "ignored"
)

// IssuePriority is how urgent an issue is. A new issue takes it from its level; after that it
// is the team's call and later events leave it alone.
type IssuePriority string

const (
	PriorityHigh   IssuePriority = "high"
	PriorityMedium IssuePriority = "medium"
	PriorityLow    IssuePriority = "low"
)

func PriorityForLevel(level string) IssuePriority {
	switch level {
	case "fatal", "error":
		return PriorityHigh
	case "warning":
		return PriorityMedium
	default:
		return PriorityLow
	}
}

// NewEvent is a processed event ready to be stored under the issue its Hash names.
type NewEvent struct {
	// QueueID is the ingest_queue row the event came from; saving removes it.
	QueueID         int64
	ProjectID       int64
	EventID         string
	Hash            string
	GroupingVersion int
	Type            string
	Title           string
	Culprit         string
	// Metadata is JSON describing the main exception, shown in issue lists.
	Metadata    string
	Level       string
	Platform    string
	Timestamp   time.Time
	ReceivedAt  time.Time
	Release     string
	Environment string
	TraceID     string
	SpanID      string
	// UserKey identifies the affected user; empty for anonymous events.
	UserKey string
	// Tags are the event's indexed tags, which issues are filtered and broken down by.
	Tags map[string]string
	// Payload is the encoded event.
	Payload []byte
}

// SaveResult counts what a SaveEvents call did.
type SaveResult struct {
	Saved int
	// Duplicates were already stored: an SDK retried, or a worker's lease ran out mid-batch.
	Duplicates int
	// Dropped belonged to projects deleted since they were queued.
	Dropped   int
	NewIssues int
	Regressed int
	// Woken were ignored until a number of events or users, which these events reached.
	Woken int
	// Alerts were queued for delivery about new and regressed issues.
	Alerts int
}

// SaveEvents stores a batch of events, creating or updating their issues, and removes their
// queue rows, all in one transaction. An event ID already stored for the project is skipped
// without counting, so a batch can safely be saved again after a failure.
//
// Postgres rows are locked in one order (projects, releases and environments, the issue
// counters of projects getting new issues, then issues by hash) so that concurrent workers
// wait for each other instead of deadlocking. Alerts are queued last and only insert rows.
func (s *Store) SaveEvents(ctx context.Context, events []NewEvent) (SaveResult, error) {
	var res SaveResult
	if len(events) == 0 {
		return res, nil
	}
	err := s.tx(ctx, func(q *queries) error {
		res = SaveResult{}
		live, err := q.lockProjects(ctx, events)
		if err != nil {
			return err
		}
		var kept []NewEvent
		for _, e := range events {
			if live[e.ProjectID] {
				kept = append(kept, e)
			} else {
				res.Dropped++
			}
		}
		releases, err := q.touchReleases(ctx, kept)
		if err != nil {
			return err
		}
		if err := q.touchEnvironments(ctx, kept); err != nil {
			return err
		}
		counters, err := q.lockIssueCounters(ctx, kept)
		if err != nil {
			return err
		}
		var (
			alerts []alertTrigger
			seen   []issueSeen
		)
		for _, group := range groupByIssue(kept) {
			if err := q.saveIssueEvents(ctx, group, releases, counters, &res, &alerts, &seen); err != nil {
				return err
			}
		}
		if err := counters.save(ctx, q); err != nil {
			return err
		}
		if res.Alerts, err = q.enqueueAlerts(ctx, alerts); err != nil {
			return err
		}
		spikes, err := q.enqueueSpikes(ctx, seen)
		if err != nil {
			return err
		}
		res.Alerts += spikes
		return q.deleteQueued(ctx, events)
	})
	return res, err
}

func (q *queries) lockProjects(ctx context.Context, events []NewEvent) (map[int64]bool, error) {
	var ids []any
	seen := map[int64]bool{}
	for _, e := range events {
		if !seen[e.ProjectID] {
			seen[e.ProjectID] = true
			ids = append(ids, e.ProjectID)
		}
	}
	query := `SELECT id FROM projects WHERE id IN (` + placeholders(len(ids)) + `) ORDER BY id`
	if q.dialect == db.Postgres {
		// Keeps the projects from being deleted until commit without blocking ingestion, which
		// takes a stronger lock to update the project's event count.
		query += ` FOR KEY SHARE`
	}
	rows, err := q.write.QueryContext(ctx, q.dialect.Rebind(query), ids...)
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

type releaseKey struct {
	projectID int64
	version   string
}

// seenRange is when something was first and last seen in a batch.
type seenRange struct{ first, last int64 }

func (r *seenRange) add(at int64) {
	if r.first == 0 || at < r.first {
		r.first = at
	}
	r.last = max(r.last, at)
}

func sortedKeys[K comparable](m map[K]*seenRange, cmpFn func(a, b K) int) []K {
	keys := make([]K, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return sortKeys(keys, cmpFn)
}

// sortKeys orders keys so rows are always written, and on Postgres locked, in one order.
func sortKeys[K any](keys []K, cmpFn func(a, b K) int) []K {
	slices.SortFunc(keys, cmpFn)
	return keys
}

func compareRelease(a, b releaseKey) int {
	return cmp.Or(cmp.Compare(a.projectID, b.projectID), strings.Compare(a.version, b.version))
}

// touchReleases records the releases in the batch and returns when each was first seen,
// which decides whether an event is from before or after a fix.
func (q *queries) touchReleases(ctx context.Context, events []NewEvent) (map[releaseKey]int64, error) {
	seen := map[releaseKey]*seenRange{}
	for _, e := range events {
		if e.Release == "" {
			continue
		}
		k := releaseKey{e.ProjectID, e.Release}
		if seen[k] == nil {
			seen[k] = &seenRange{}
		}
		seen[k].add(db.Millis(e.Timestamp))
	}
	firstSeen := map[releaseKey]int64{}
	for _, k := range sortedKeys(seen, compareRelease) {
		r := seen[k]
		var first int64
		err := q.writeRow(ctx, `
			INSERT INTO releases (project_id, version, first_seen_at, last_seen_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (project_id, version) DO UPDATE SET
				first_seen_at = CASE WHEN excluded.first_seen_at < releases.first_seen_at THEN excluded.first_seen_at ELSE releases.first_seen_at END,
				last_seen_at = CASE WHEN excluded.last_seen_at > releases.last_seen_at THEN excluded.last_seen_at ELSE releases.last_seen_at END
			RETURNING first_seen_at`, k.projectID, k.version, r.first, r.last).Scan(&first)
		if err != nil {
			return nil, err
		}
		firstSeen[k] = first
	}
	return firstSeen, nil
}

func (q *queries) touchEnvironments(ctx context.Context, events []NewEvent) error {
	seen := map[releaseKey]*seenRange{}
	for _, e := range events {
		if e.Environment == "" {
			continue
		}
		k := releaseKey{e.ProjectID, e.Environment}
		if seen[k] == nil {
			seen[k] = &seenRange{}
		}
		seen[k].add(db.Millis(e.Timestamp))
	}
	for _, k := range sortedKeys(seen, compareRelease) {
		r := seen[k]
		_, err := q.exec(ctx, `
			INSERT INTO environments (project_id, name, first_seen_at, last_seen_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (project_id, name) DO UPDATE SET
				first_seen_at = CASE WHEN excluded.first_seen_at < environments.first_seen_at THEN excluded.first_seen_at ELSE environments.first_seen_at END,
				last_seen_at = CASE WHEN excluded.last_seen_at > environments.last_seen_at THEN excluded.last_seen_at ELSE environments.last_seen_at END`,
			k.projectID, k.version, r.first, r.last)
		if err != nil {
			return err
		}
	}
	return nil
}

// groupByIssue splits events by project and hash, ordered so every worker locks issues in the
// same order; each group's events are ordered by time.
func groupByIssue(events []NewEvent) [][]NewEvent {
	sorted := slices.Clone(events)
	slices.SortStableFunc(sorted, func(a, b NewEvent) int {
		return cmp.Or(
			cmp.Compare(a.ProjectID, b.ProjectID),
			strings.Compare(a.Hash, b.Hash),
			a.Timestamp.Compare(b.Timestamp),
		)
	})
	var groups [][]NewEvent
	for i, e := range sorted {
		if i == 0 || e.ProjectID != sorted[i-1].ProjectID || e.Hash != sorted[i-1].Hash {
			groups = append(groups, nil)
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], e)
	}
	return groups
}

// issueCounters holds the last issue number of each project that gets new issues in a batch.
// Their rows stay locked until commit, so numbers are never handed out twice.
type issueCounters struct {
	last    map[int64]int64
	changed map[int64]bool
}

// lockIssueCounters locks the counters of the projects whose events have hashes without an
// issue yet. Taking them before any issue keeps the lock order fixed.
func (q *queries) lockIssueCounters(ctx context.Context, events []NewEvent) (*issueCounters, error) {
	type key struct {
		projectID int64
		hash      string
	}
	var keys []key
	seen := map[key]bool{}
	for _, e := range events {
		k := key{e.ProjectID, e.Hash}
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	known := map[key]bool{}
	for chunk := range slices.Chunk(keys, enqueueChunk/2) {
		args := make([]any, 0, 2*len(chunk))
		pairs := make([]string, 0, len(chunk))
		for _, k := range chunk {
			args = append(args, k.projectID, k.hash)
			pairs = append(pairs, "(?, ?)")
		}
		rows, err := q.query(ctx, `SELECT project_id, hash FROM issue_hashes WHERE (project_id, hash) IN (`+strings.Join(pairs, ", ")+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var k key
			if err := rows.Scan(&k.projectID, &k.hash); err != nil {
				_ = rows.Close()
				return nil, err
			}
			known[k] = true
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	var projects []int64
	for _, k := range keys {
		if !known[k] && !slices.Contains(projects, k.projectID) {
			projects = append(projects, k.projectID)
		}
	}
	slices.Sort(projects)
	c := &issueCounters{last: map[int64]int64{}, changed: map[int64]bool{}}
	for _, id := range projects {
		if err := c.lock(ctx, q, id); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (c *issueCounters) lock(ctx context.Context, q *queries, projectID int64) error {
	var last int64
	// The no-op update locks an existing row, as the insert locks a new one.
	err := q.writeRow(ctx, `
		INSERT INTO issue_counters (project_id, last_number) VALUES (?, 0)
		ON CONFLICT (project_id) DO UPDATE SET last_number = issue_counters.last_number
		RETURNING last_number`, projectID).Scan(&last)
	c.last[projectID] = last
	return err
}

func (c *issueCounters) next(ctx context.Context, q *queries, projectID int64) (int64, error) {
	if _, ok := c.last[projectID]; !ok {
		// The issue for a hash was deleted after the counters were locked. Locking out of order
		// here can deadlock, which aborts the batch to be tried again.
		if err := c.lock(ctx, q, projectID); err != nil {
			return 0, err
		}
	}
	c.last[projectID]++
	c.changed[projectID] = true
	return c.last[projectID], nil
}

func (c *issueCounters) save(ctx context.Context, q *queries) error {
	for id := range c.changed {
		if _, err := q.exec(ctx, `UPDATE issue_counters SET last_number = ? WHERE project_id = ?`, c.last[id], id); err != nil {
			return err
		}
	}
	return nil
}

type issueState struct {
	id                    int64
	status                IssueStatus
	resolvedAt            sql.NullInt64
	resolvedInRelease     sql.NullString
	resolvedInNextRelease bool
	lastSeen              int64
	timesSeen             int64
	usersSeen             int64
	snoozeUntil           sql.NullInt64
	snoozeUntilEvents     sql.NullInt64
	snoozeUntilUsers      sql.NullInt64
}

// wakes reports whether an ignored issue's snooze ends with these events and users.
func (s issueState) wakes(events, users int64, now int64) bool {
	if s.status != IssueIgnored {
		return false
	}
	return (s.snoozeUntil.Valid && now >= s.snoozeUntil.Int64) ||
		(s.snoozeUntilEvents.Valid && s.timesSeen+events >= s.snoozeUntilEvents.Int64) ||
		(s.snoozeUntilUsers.Valid && s.usersSeen+users >= s.snoozeUntilUsers.Int64)
}

// saveIssueEvents stores one issue's events from the batch and updates the issue.
func (q *queries) saveIssueEvents(ctx context.Context, group []NewEvent, releases map[releaseKey]int64, counters *issueCounters, res *SaveResult, alerts *[]alertTrigger, seen *[]issueSeen) error {
	first := group[0]
	issue, created, err := q.findOrCreateIssue(ctx, first, counters)
	if err != nil {
		return err
	}

	var inserted []NewEvent
	for _, e := range group {
		var id int64
		err := q.writeRow(ctx, `
			INSERT INTO events (project_id, issue_id, event_id, timestamp, received_at, level, title, release, environment, trace_id, span_id, payload)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (project_id, event_id) DO NOTHING
			RETURNING id`,
			e.ProjectID, issue.id, e.EventID, db.Millis(e.Timestamp), db.Millis(e.ReceivedAt), e.Level, e.Title,
			nullString(e.Release), nullString(e.Environment), nullString(e.TraceID), nullString(e.SpanID), e.Payload).Scan(&id)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			res.Duplicates++
			continue
		case err != nil:
			return err
		}
		inserted = append(inserted, e)
	}
	if len(inserted) == 0 {
		if created {
			// Every event was already stored under another issue, as can happen after the
			// grouping of a retried event changed; drop the empty issue again.
			_, err := q.exec(ctx, `DELETE FROM issues WHERE id = ?`, issue.id)
			return err
		}
		return nil
	}
	res.Saved += len(inserted)
	if created {
		res.NewIssues++
		*alerts = append(*alerts, alertTrigger{issue.id, first.ProjectID, AlertNewIssue})
	}

	latest := inserted[len(inserted)-1]
	regressed := false
	if !created && issue.status == IssueResolved {
		fixed, err := q.fixedReleaseSeen(ctx, first.ProjectID, issue, releases)
		if err != nil {
			return err
		}
		regressed = slices.ContainsFunc(inserted, func(e NewEvent) bool { return regresses(issue, e, fixed, releases) })
	}
	newUsers, err := q.touchIssueUsers(ctx, issue.id, inserted)
	if err != nil {
		return err
	}
	if err := q.touchIssueValues(ctx, issue.id, inserted); err != nil {
		return err
	}
	now := q.nowMillis()
	set := `
		times_seen = times_seen + ?,
		users_seen = users_seen + ?,
		first_seen_at = CASE WHEN ? < first_seen_at THEN ? ELSE first_seen_at END,
		updated_at = ?`
	args := []any{len(inserted), newUsers, db.Millis(first.Timestamp), db.Millis(first.Timestamp), now}
	if db.Millis(latest.Timestamp) >= issue.lastSeen {
		// The newest event names the issue, as its title and culprit change with the code.
		set += `,
		last_seen_at = ?, title = ?, culprit = ?, metadata = ?, level = ?,
		last_release = COALESCE(?, last_release)`
		args = append(args, db.Millis(latest.Timestamp), latest.Title, latest.Culprit, latest.Metadata, latest.Level,
			nullString(latest.Release))
	}
	if regressed {
		set += `,
		status = 'unresolved', resolved_at = NULL, resolved_in_release = NULL, resolved_in_next_release = FALSE,
		regressed_at = ?`
		args = append(args, now)
		res.Regressed++
		*alerts = append(*alerts, alertTrigger{issue.id, first.ProjectID, AlertRegression})
	}
	woken := issue.wakes(int64(len(inserted)), int64(newUsers), now)
	if woken {
		set += `,
		status = 'unresolved', ` + clearSnooze
		res.Woken++
	}
	// Ignored and resolved issues stay quiet; only open ones can spike.
	if created || regressed || woken || issue.status == IssueUnresolved {
		*seen = append(*seen, issueSeen{issue.id, first.ProjectID})
	}
	if _, err := q.exec(ctx, `UPDATE issues SET `+set+` WHERE id = ?`, append(args, issue.id)...); err != nil {
		return err
	}
	return q.countHourly(ctx, issue.id, inserted)
}

// regresses reports whether an event shows a resolved issue is back: it happened after the
// issue was resolved and, for issues resolved in a release, comes from that release or a later
// one; for issues resolved in the next release, from a release first seen after resolving.
// Events without a release count, since nothing shows they ran the old code.
func regresses(issue issueState, e NewEvent, fixed sql.NullInt64, releases map[releaseKey]int64) bool {
	if issue.resolvedAt.Valid && db.Millis(e.Timestamp) <= issue.resolvedAt.Int64 {
		return false
	}
	if e.Release == "" {
		return true
	}
	if issue.resolvedInNextRelease {
		return releases[releaseKey{e.ProjectID, e.Release}] > issue.resolvedAt.Int64
	}
	if !issue.resolvedInRelease.Valid {
		return true
	}
	if !fixed.Valid {
		// The fixed release has not been seen yet, so the event must come from an older one.
		return false
	}
	return releases[releaseKey{e.ProjectID, e.Release}] >= fixed.Int64
}

// fixedReleaseSeen is when the release an issue was resolved in was first seen, if it has been.
func (q *queries) fixedReleaseSeen(ctx context.Context, projectID int64, issue issueState, releases map[releaseKey]int64) (sql.NullInt64, error) {
	if !issue.resolvedInRelease.Valid {
		return sql.NullInt64{}, nil
	}
	if at, ok := releases[releaseKey{projectID, issue.resolvedInRelease.String}]; ok {
		return sql.NullInt64{Int64: at, Valid: true}, nil
	}
	var at sql.NullInt64
	err := q.writeRow(ctx, `SELECT first_seen_at FROM releases WHERE project_id = ? AND version = ?`,
		projectID, issue.resolvedInRelease.String).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return sql.NullInt64{}, nil
	}
	return at, err
}

func (q *queries) findOrCreateIssue(ctx context.Context, e NewEvent, counters *issueCounters) (issueState, bool, error) {
	issue, err := q.issueByHash(ctx, e.ProjectID, e.Hash)
	if err == nil {
		return issue, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return issueState{}, false, err
	}

	number, err := counters.next(ctx, q, e.ProjectID)
	if err != nil {
		return issueState{}, false, err
	}
	now, ts := q.nowMillis(), db.Millis(e.Timestamp)
	issue = issueState{status: IssueUnresolved, lastSeen: ts}
	err = q.writeRow(ctx, `
		INSERT INTO issues (project_id, number, type, title, culprit, level, priority, platform, metadata,
			first_seen_at, last_seen_at, first_release, last_release, grouping_version, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`,
		e.ProjectID, number, e.Type, e.Title, e.Culprit, e.Level, PriorityForLevel(e.Level), e.Platform, e.Metadata,
		ts, ts, nullString(e.Release), nullString(e.Release), e.GroupingVersion, now, now).Scan(&issue.id)
	if err != nil {
		return issueState{}, false, err
	}
	// Another worker may have created the issue for this hash meanwhile, if it found the hash
	// missing before this worker's lock on the counter. Postgres makes this insert wait for that
	// worker's commit and then do nothing, and the issue it created is used instead.
	var hashIssue int64
	err = q.writeRow(ctx, `
		INSERT INTO issue_hashes (project_id, hash, issue_id, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (project_id, hash) DO NOTHING
		RETURNING issue_id`, e.ProjectID, e.Hash, issue.id, now).Scan(&hashIssue)
	if err == nil {
		return issue, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return issueState{}, false, err
	}
	if _, err := q.exec(ctx, `DELETE FROM issues WHERE id = ?`, issue.id); err != nil {
		return issueState{}, false, err
	}
	issue, err = q.issueByHash(ctx, e.ProjectID, e.Hash)
	return issue, false, err
}

func (q *queries) issueByHash(ctx context.Context, projectID int64, hash string) (issueState, error) {
	var s issueState
	query := `
		SELECT i.id, i.status, i.resolved_at, i.resolved_in_release, i.resolved_in_next_release, i.last_seen_at,
			i.times_seen, i.users_seen, i.snooze_until, i.snooze_until_events, i.snooze_until_users
		FROM issue_hashes h JOIN issues i ON i.id = h.issue_id
		WHERE h.project_id = ? AND h.hash = ?`
	if q.dialect == db.Postgres {
		// Lock the issue now, in hash order, rather than at the UPDATE later.
		query += ` FOR NO KEY UPDATE OF i`
	}
	err := q.writeRow(ctx, query, projectID, hash).Scan(&s.id, &s.status, &s.resolvedAt, &s.resolvedInRelease,
		&s.resolvedInNextRelease, &s.lastSeen, &s.timesSeen, &s.usersSeen, &s.snoozeUntil, &s.snoozeUntilEvents,
		&s.snoozeUntilUsers)
	return s, err
}

// touchIssueUsers records the users the events affected and returns how many are new to the
// issue.
func (q *queries) touchIssueUsers(ctx context.Context, issueID int64, events []NewEvent) (int, error) {
	seen := map[string]*seenRange{}
	for _, e := range events {
		if e.UserKey == "" {
			continue
		}
		if seen[e.UserKey] == nil {
			seen[e.UserKey] = &seenRange{}
		}
		seen[e.UserKey].add(db.Millis(e.Timestamp))
	}
	added := 0
	for _, key := range sortedKeys(seen, strings.Compare) {
		r := seen[key]
		var got string
		err := q.writeRow(ctx, `
			INSERT INTO issue_users (issue_id, user_key, first_seen_at, last_seen_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (issue_id, user_key) DO NOTHING
			RETURNING user_key`, issueID, key, r.first, r.last).Scan(&got)
		switch {
		case err == nil:
			added++
		case errors.Is(err, sql.ErrNoRows):
			_, err = q.exec(ctx, `
				UPDATE issue_users SET last_seen_at = ?
				WHERE issue_id = ? AND user_key = ? AND last_seen_at < ?`, r.last, issueID, key, r.last)
			if err != nil {
				return 0, err
			}
		default:
			return 0, err
		}
	}
	return added, nil
}

// countHourly adds the events to the issue's per-hour counts, which draw its activity chart.
func (q *queries) countHourly(ctx context.Context, issueID int64, events []NewEvent) error {
	counts := map[int64]int64{}
	for _, e := range events {
		counts[db.Millis(e.Timestamp.Truncate(time.Hour))]++
	}
	hours := make([]int64, 0, len(counts))
	for h := range counts {
		hours = append(hours, h)
	}
	slices.Sort(hours)
	for _, h := range hours {
		_, err := q.exec(ctx, `
			INSERT INTO issue_hourly (issue_id, hour, count) VALUES (?, ?, ?)
			ON CONFLICT (issue_id, hour) DO UPDATE SET count = issue_hourly.count + excluded.count`,
			issueID, h, counts[h])
		if err != nil {
			return err
		}
	}
	return nil
}

func (q *queries) deleteQueued(ctx context.Context, events []NewEvent) error {
	ids := make([]any, 0, len(events))
	for _, e := range events {
		ids = append(ids, e.QueueID)
	}
	for chunk := range slices.Chunk(ids, enqueueChunk) {
		if _, err := q.exec(ctx, `DELETE FROM ingest_queue WHERE id IN (`+placeholders(len(chunk))+`)`, chunk...); err != nil {
			return err
		}
	}
	return nil
}

func nullString(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

type Issue struct {
	ID                int64
	ProjectID         int64
	Number            int64
	Type              string
	Title             string
	Culprit           string
	Level             string
	Priority          IssuePriority
	Platform          string
	Metadata          string
	Status            IssueStatus
	ResolvedAt        *time.Time
	ResolvedInRelease string
	// ResolvedInNextRelease issues reopen on events from releases first seen after resolving.
	ResolvedInNextRelease bool
	RegressedAt           *time.Time
	// AssigneeID is the member who owns the issue; 0 when nobody does.
	AssigneeID int64
	// An ignored issue with any of these is snoozed: it comes back at SnoozeUntil, or once it
	// has SnoozeUntilEvents events or SnoozeUntilUsers users in all; 0 means not set.
	SnoozeUntil       *time.Time
	SnoozeUntilEvents int64
	SnoozeUntilUsers  int64
	FirstSeenAt       time.Time
	LastSeenAt        time.Time
	TimesSeen         int64
	UsersSeen         int64
	FirstRelease      string
	LastRelease       string
	GroupingVersion   int
	// PeriodEvents and PeriodUsers count from a list's IssueFilter.Since on; without one, and
	// outside lists, they are TimesSeen and UsersSeen.
	PeriodEvents int64
	PeriodUsers  int64
}

const issueColumns = `id, project_id, number, type, title, culprit, level, priority, platform, metadata, status,
	resolved_at, resolved_in_release, regressed_at, first_seen_at, last_seen_at, times_seen, users_seen,
	first_release, last_release, grouping_version, resolved_in_next_release, assignee_id, snooze_until,
	snooze_until_events, snooze_until_users`

func scanIssue(row interface{ Scan(...any) error }) (Issue, error) {
	var (
		i                                     Issue
		resolvedAt, regressedAt               sql.NullInt64
		firstSeen, lastSeen                   int64
		resolvedIn, firstRelease, lastRelease sql.NullString
		assignee, snoozeUntil                 sql.NullInt64
		snoozeEvents, snoozeUsers             sql.NullInt64
	)
	err := row.Scan(&i.ID, &i.ProjectID, &i.Number, &i.Type, &i.Title, &i.Culprit, &i.Level, &i.Priority, &i.Platform, &i.Metadata,
		&i.Status, &resolvedAt, &resolvedIn, &regressedAt, &firstSeen, &lastSeen, &i.TimesSeen, &i.UsersSeen,
		&firstRelease, &lastRelease, &i.GroupingVersion, &i.ResolvedInNextRelease, &assignee, &snoozeUntil,
		&snoozeEvents, &snoozeUsers)
	if err != nil {
		return Issue{}, err
	}
	i.ResolvedAt, i.RegressedAt = nullMillis(resolvedAt), nullMillis(regressedAt)
	i.FirstSeenAt, i.LastSeenAt = db.FromMillis(firstSeen), db.FromMillis(lastSeen)
	i.ResolvedInRelease, i.FirstRelease, i.LastRelease = resolvedIn.String, firstRelease.String, lastRelease.String
	i.PeriodEvents, i.PeriodUsers = i.TimesSeen, i.UsersSeen
	i.AssigneeID, i.SnoozeUntil = assignee.Int64, nullMillis(snoozeUntil)
	i.SnoozeUntilEvents, i.SnoozeUntilUsers = snoozeEvents.Int64, snoozeUsers.Int64
	return i, nil
}

// Issues lists a project's issues, most recently seen first.
func (q *queries) Issues(ctx context.Context, projectID int64) ([]Issue, error) {
	rows, err := q.query(ctx, `SELECT `+issueColumns+` FROM issues WHERE project_id = ? ORDER BY last_seen_at DESC, id DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Issue
	for rows.Next() {
		i, err := scanIssue(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (q *queries) IssueByID(ctx context.Context, id int64) (Issue, error) {
	i, err := scanIssue(q.queryRow(ctx, `SELECT `+issueColumns+` FROM issues WHERE id = ?`, id))
	return i, notFound(err)
}

// StoredEvent is an event row; Payload is the encoded event.
type StoredEvent struct {
	ID          int64
	ProjectID   int64
	IssueID     int64
	EventID     string
	Timestamp   time.Time
	ReceivedAt  time.Time
	Level       string
	Title       string
	Release     string
	Environment string
	TraceID     string
	Payload     []byte
}

const eventColumns = `id, project_id, issue_id, event_id, timestamp, received_at, level, title, release, environment, trace_id, payload`

func scanEvent(row interface{ Scan(...any) error }) (StoredEvent, error) {
	var (
		e                             StoredEvent
		ts, received                  int64
		release, environment, traceID sql.NullString
	)
	err := row.Scan(&e.ID, &e.ProjectID, &e.IssueID, &e.EventID, &ts, &received, &e.Level, &e.Title,
		&release, &environment, &traceID, &e.Payload)
	if err != nil {
		return StoredEvent{}, err
	}
	e.Timestamp, e.ReceivedAt = db.FromMillis(ts), db.FromMillis(received)
	e.Release, e.Environment, e.TraceID = release.String, environment.String, traceID.String
	return e, nil
}

func (q *queries) EventByID(ctx context.Context, projectID int64, eventID string) (StoredEvent, error) {
	e, err := scanEvent(q.queryRow(ctx, `SELECT `+eventColumns+` FROM events WHERE project_id = ? AND event_id = ?`, projectID, eventID))
	return e, notFound(err)
}

// IssueEvents lists an issue's stored events, newest first.
func (q *queries) IssueEvents(ctx context.Context, issueID int64) ([]StoredEvent, error) {
	rows, err := q.query(ctx, `SELECT `+eventColumns+` FROM events WHERE issue_id = ? ORDER BY id DESC`, issueID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []StoredEvent
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// HourlyCount is how many events an issue had in the hour starting at Hour.
type HourlyCount struct {
	Hour  time.Time
	Count int64
}

func (q *queries) IssueHourly(ctx context.Context, issueID int64) ([]HourlyCount, error) {
	rows, err := q.query(ctx, `SELECT hour, count FROM issue_hourly WHERE issue_id = ? ORDER BY hour`, issueID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []HourlyCount
	for rows.Next() {
		var (
			h     int64
			count int64
		)
		if err := rows.Scan(&h, &count); err != nil {
			return nil, err
		}
		out = append(out, HourlyCount{Hour: db.FromMillis(h), Count: count})
	}
	return out, rows.Err()
}
