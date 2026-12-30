package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/traceletsh/tracelet/internal/db"
)

// retentionChunk is how many rows one delete statement removes, so cleanup runs as many short
// transactions and never holds the write lock long enough to stall ingestion.
var retentionChunk int64 = 1000

type RetentionResult struct {
	Events   int64
	Issues   int64
	CheckIns int64
	// Health counts rows of release health removed.
	Health int64
}

// ApplyRetention deletes what each organization no longer keeps: events received more than its
// retention (or defaultDays) ago, issues not seen in that time with all they hold, hourly
// counts, cron runs and release health older than that, and events beyond maxPerIssue per issue, oldest first. Issue counts
// such as times_seen are kept.
func (s *Store) ApplyRetention(ctx context.Context, defaultDays, maxPerIssue int) (RetentionResult, error) {
	var res RetentionResult
	orgs, err := s.retentionDays(ctx, retainEvents, defaultDays)
	if err != nil {
		return res, err
	}
	now := s.now()
	for orgID, days := range orgs {
		cutoff := db.Millis(now.Add(-time.Duration(days) * 24 * time.Hour))
		// Events first, so the issues deleted next have none left to cascade to.
		n, err := s.deleteChunks(ctx, `
			DELETE FROM events WHERE id IN (
				SELECT e.id FROM events e JOIN projects p ON p.id = e.project_id
				WHERE p.organization_id = ? AND e.received_at < ? LIMIT ?)`, orgID, cutoff)
		res.Events += n
		if err != nil {
			return res, err
		}
		// The outer last_seen_at check is evaluated again on Postgres when a worker saving an
		// event for the issue commits first; the subquery's check is not, and would delete the
		// issue along with the event that just arrived. An issue that still has events stays:
		// one sent late, dated before the cutoff, must not take the issue and itself with it.
		n, err = s.deleteChunks(ctx, `
			DELETE FROM issues WHERE last_seen_at < ? AND id IN (
				SELECT i.id FROM issues i JOIN projects p ON p.id = i.project_id
				WHERE p.organization_id = ? AND i.last_seen_at < ?
				AND NOT EXISTS (SELECT 1 FROM events e WHERE e.issue_id = i.id) LIMIT ?)`, cutoff, orgID, cutoff)
		res.Issues += n
		if err != nil {
			return res, err
		}
		n, err = s.deleteChunks(ctx, `
			DELETE FROM monitor_checkins WHERE id IN (
				SELECT c.id FROM monitor_checkins c JOIN monitors m ON m.id = c.monitor_id
				JOIN projects p ON p.id = m.project_id
				WHERE p.organization_id = ? AND c.received_at < ? LIMIT ?)`, orgID, cutoff)
		res.CheckIns += n
		if err != nil {
			return res, err
		}
		for _, del := range []string{
			`DELETE FROM health_buckets WHERE id IN (
				SELECT h.id FROM health_buckets h JOIN projects p ON p.id = h.project_id
				WHERE p.organization_id = ? AND h.hour < ? LIMIT ?)`,
			`DELETE FROM health_users WHERE id IN (
				SELECT h.id FROM health_users h JOIN projects p ON p.id = h.project_id
				WHERE p.organization_id = ? AND h.day < ? LIMIT ?)`,
		} {
			n, err = s.deleteChunks(ctx, del, orgID, cutoff)
			res.Health += n
			if err != nil {
				return res, err
			}
		}
		_, err = s.deleteChunks(ctx, `
			DELETE FROM issue_hourly WHERE (issue_id, hour) IN (
				SELECT h.issue_id, h.hour FROM issue_hourly h
				JOIN issues i ON i.id = h.issue_id JOIN projects p ON p.id = i.project_id
				WHERE p.organization_id = ? AND h.hour < ? LIMIT ?)`, orgID, cutoff)
		if err != nil {
			return res, err
		}
	}
	n, err := s.capIssueEvents(ctx, maxPerIssue)
	res.Events += n
	return res, err
}

// retainColumn names the organizations column that overrides one kind of data's retention.
type retainColumn string

const (
	retainEvents retainColumn = "retention_days"
	retainTraces retainColumn = "trace_retention_days"
	retainLogs   retainColumn = "log_retention_days"
)

// retentionDays returns how many days each organization keeps one kind of data: its own
// setting when it has one, else defaultDays, the server's from its environment.
func (s *Store) retentionDays(ctx context.Context, column retainColumn, defaultDays int) (map[int64]int, error) {
	rows, err := s.query(ctx, `SELECT id, `+string(column)+` FROM organizations`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[int64]int{}
	for rows.Next() {
		var (
			id   int64
			days sql.NullInt64
		)
		if err := rows.Scan(&id, &days); err != nil {
			return nil, err
		}
		out[id] = defaultDays
		if days.Valid {
			out[id] = int(days.Int64)
		}
	}
	return out, rows.Err()
}

// deleteChunks runs a delete whose last parameter is its row limit until it deletes fewer rows
// than the limit.
func (s *Store) deleteChunks(ctx context.Context, query string, args ...any) (int64, error) {
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		res, err := s.exec(ctx, query, append(args, retentionChunk)...)
		if err != nil {
			return total, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return total, err
		}
		total += n
		if n < retentionChunk {
			return total, nil
		}
	}
}

// capIssueEvents keeps the newest maxPerIssue events of each issue. Only issues seen more often
// than that can have too many, which spares counting the events of all the others.
func (s *Store) capIssueEvents(ctx context.Context, maxPerIssue int) (int64, error) {
	rows, err := s.query(ctx, `SELECT id FROM issues WHERE times_seen > ?`, maxPerIssue)
	if err != nil {
		return 0, err
	}
	var issues []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return 0, err
		}
		issues = append(issues, id)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	var total int64
	for _, issueID := range issues {
		var newestDropped int64
		err := s.queryRow(ctx, `SELECT id FROM events WHERE issue_id = ? ORDER BY id DESC LIMIT 1 OFFSET ?`,
			issueID, maxPerIssue).Scan(&newestDropped)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return total, err
		}
		n, err := s.deleteChunks(ctx, `
			DELETE FROM events WHERE id IN (
				SELECT id FROM events WHERE issue_id = ? AND id <= ? LIMIT ?)`, issueID, newestDropped)
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}
