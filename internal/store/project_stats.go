package store

import (
	"context"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
)

// ProjectIssueCounts summarizes a project's issues for its overview.
type ProjectIssueCounts struct {
	Unresolved   int64
	HighPriority int64 // unresolved and high priority
	Regressed    int64 // unresolved after coming back
	New          int64 // first seen since the time asked for, whatever their status
}

func (q *queries) ProjectIssueCounts(ctx context.Context, projectID int64, newSince time.Time) (ProjectIssueCounts, error) {
	var c ProjectIssueCounts
	err := q.queryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN status = 'unresolved' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'unresolved' AND priority = 'high' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'unresolved' AND regressed_at IS NOT NULL THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN first_seen_at >= ? THEN 1 ELSE 0 END), 0)
		FROM issues WHERE project_id = ?`, db.Millis(newSince), projectID).
		Scan(&c.Unresolved, &c.HighPriority, &c.Regressed, &c.New)
	return c, err
}

// ProjectHourly returns a project's events per hour from since on, summed over its issues.
func (q *queries) ProjectHourly(ctx context.Context, projectID int64, since time.Time) ([]HourlyCount, error) {
	rows, err := q.query(ctx, `
		SELECT h.hour, SUM(h.count) FROM issue_hourly h JOIN issues i ON i.id = h.issue_id
		WHERE i.project_id = ? AND h.hour >= ?
		GROUP BY h.hour ORDER BY h.hour`, projectID, db.Millis(since))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []HourlyCount
	for rows.Next() {
		var hour, count int64
		if err := rows.Scan(&hour, &count); err != nil {
			return nil, err
		}
		out = append(out, HourlyCount{Hour: db.FromMillis(hour), Count: count})
	}
	return out, rows.Err()
}
