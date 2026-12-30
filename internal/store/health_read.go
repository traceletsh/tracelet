package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/db"
	"github.com/traceletsh/tracelet/internal/health"
)

// HealthCounts counts sessions or requests by how they ended, indexed by health.Outcome.
type HealthCounts [5]int64

func (c HealthCounts) Total() int64 {
	var n int64
	for _, v := range c {
		n += v
	}
	return n
}

// Failed counts those that crashed or hit an unhandled error.
func (c HealthCounts) Failed() int64 { return c[health.Unhandled] + c[health.Crashed] }

func (c *HealthCounts) add(o HealthCounts) {
	for i := range c {
		c[i] += o[i]
	}
}

type ReleaseHealth struct {
	ProjectID   int64
	Version     string
	FirstSeenAt time.Time
	LastSeenAt  time.Time
	Sessions    HealthCounts
	Requests    HealthCounts
	// Users and FailedUsers count distinct users, and those whose session failed at least once.
	Users       int64
	FailedUsers int64
	// NewIssues counts issues first seen in the release, whenever that was.
	NewIssues int64
}

type ReleaseFilter struct {
	ProjectIDs   []int64
	Environments []string
	// Since and Until bound the period counted, falling on hours.
	Since, Until time.Time
	// Version limits the list to one release.
	Version string
	Limit   int
}

type releaseRef struct {
	project int64
	version string
}

// ReleaseHealthList lists the releases seen in the period, newest first, with how they did in it.
// With Version set, it lists that release alone.
func (s *Store) ReleaseHealthList(ctx context.Context, f ReleaseFilter) ([]ReleaseHealth, error) {
	if len(f.ProjectIDs) == 0 {
		return nil, nil
	}
	args := []any{}
	where := "project_id IN (" + placeholders(len(f.ProjectIDs)) + ")"
	for _, id := range f.ProjectIDs {
		args = append(args, id)
	}
	// One release is listed whenever it was last seen, so its page opens with empty counts.
	if f.Version != "" {
		where += " AND version = ?"
		args = append(args, f.Version)
	} else {
		where += " AND last_seen_at >= ?"
		args = append(args, db.Millis(f.Since))
	}
	rows, err := s.query(ctx, `
		SELECT project_id, version, first_seen_at, last_seen_at FROM releases
		WHERE `+where+` ORDER BY first_seen_at DESC, id DESC LIMIT ?`, append(args, f.Limit)...)
	if err != nil {
		return nil, err
	}
	var out []ReleaseHealth
	index := map[releaseRef]int{}
	for rows.Next() {
		var (
			r           ReleaseHealth
			first, last int64
		)
		if err := rows.Scan(&r.ProjectID, &r.Version, &first, &last); err != nil {
			_ = rows.Close()
			return nil, err
		}
		r.FirstSeenAt, r.LastSeenAt = db.FromMillis(first), db.FromMillis(last)
		index[releaseRef{r.ProjectID, r.Version}] = len(out)
		out = append(out, r)
	}
	if err := closeRows(rows); err != nil || len(out) == 0 {
		return out, err
	}
	versions := make([]string, 0, len(out))
	for _, r := range out {
		versions = append(versions, r.Version)
	}
	if err := s.addBucketTotals(ctx, f, versions, out, index); err != nil {
		return nil, err
	}
	if err := s.addUserTotals(ctx, f, versions, out, index); err != nil {
		return nil, err
	}
	return out, s.addNewIssues(ctx, f.ProjectIDs, versions, out, index)
}

// healthScope is the WHERE clause shared by the health tables for a filter and releases.
func healthScope(f ReleaseFilter, versions []string, timeColumn string, since, until int64) (string, []any) {
	var b strings.Builder
	args := []any{}
	b.WriteString("project_id IN (" + placeholders(len(f.ProjectIDs)) + ")")
	for _, id := range f.ProjectIDs {
		args = append(args, id)
	}
	b.WriteString(" AND release IN (" + placeholders(len(versions)) + ")")
	for _, v := range versions {
		args = append(args, v)
	}
	b.WriteString(" AND " + timeColumn + " >= ? AND " + timeColumn + " < ?")
	args = append(args, since, until)
	if len(f.Environments) > 0 {
		b.WriteString(" AND environment IN (" + placeholders(len(f.Environments)) + ")")
		for _, e := range f.Environments {
			args = append(args, e)
		}
	}
	return b.String(), args
}

func (s *Store) addBucketTotals(ctx context.Context, f ReleaseFilter, versions []string, out []ReleaseHealth, index map[releaseRef]int) error {
	where, args := healthScope(f, versions, "hour", db.Millis(f.Since), db.Millis(f.Until))
	rows, err := s.query(ctx, `
		SELECT project_id, release, kind, SUM(healthy), SUM(errored), SUM(abnormal), SUM(unhandled), SUM(crashed)
		FROM health_buckets WHERE `+where+` GROUP BY project_id, release, kind`, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var (
			ref  releaseRef
			kind health.Kind
			c    HealthCounts
		)
		if err := rows.Scan(&ref.project, &ref.version, &kind, &c[0], &c[1], &c[2], &c[3], &c[4]); err != nil {
			_ = rows.Close()
			return err
		}
		i, ok := index[ref]
		if !ok {
			continue
		}
		if kind == health.Request {
			out[i].Requests.add(c)
		} else {
			out[i].Sessions.add(c)
		}
	}
	return closeRows(rows)
}

func (s *Store) addUserTotals(ctx context.Context, f ReleaseFilter, versions []string, out []ReleaseHealth, index map[releaseRef]int) error {
	// Users are counted by day, so the period widens to whole days.
	since := db.Millis(f.Since.UTC().Truncate(24 * time.Hour))
	where, args := healthScope(f, versions, "day", since, db.Millis(f.Until))
	rows, err := s.query(ctx, `
		SELECT project_id, release, COUNT(*), SUM(CASE WHEN worst >= ? THEN 1 ELSE 0 END) FROM (
			SELECT project_id, release, user_hash, MAX(outcome) AS worst FROM health_users
			WHERE `+where+` GROUP BY project_id, release, user_hash
		) u GROUP BY project_id, release`, append([]any{health.Unhandled}, args...)...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var (
			ref           releaseRef
			users, failed int64
		)
		if err := rows.Scan(&ref.project, &ref.version, &users, &failed); err != nil {
			_ = rows.Close()
			return err
		}
		if i, ok := index[ref]; ok {
			out[i].Users, out[i].FailedUsers = users, failed
		}
	}
	return closeRows(rows)
}

func (s *Store) addNewIssues(ctx context.Context, projectIDs []int64, versions []string, out []ReleaseHealth, index map[releaseRef]int) error {
	args := []any{}
	for _, id := range projectIDs {
		args = append(args, id)
	}
	for _, v := range versions {
		args = append(args, v)
	}
	rows, err := s.query(ctx, `
		SELECT project_id, first_release, COUNT(*) FROM issues
		WHERE project_id IN (`+placeholders(len(projectIDs))+`) AND first_release IN (`+placeholders(len(versions))+`)
		GROUP BY project_id, first_release`, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var (
			ref releaseRef
			n   int64
		)
		if err := rows.Scan(&ref.project, &ref.version, &n); err != nil {
			_ = rows.Close()
			return err
		}
		if i, ok := index[ref]; ok {
			out[i].NewIssues = n
		}
	}
	return closeRows(rows)
}

type HealthPoint struct {
	Hour     time.Time
	Sessions HealthCounts
	Requests HealthCounts
}

// ReleaseHealthSeries returns a release's counts per hour in the period, for the hours that
// have any, oldest first.
func (s *Store) ReleaseHealthSeries(ctx context.Context, f ReleaseFilter) ([]HealthPoint, error) {
	where, args := healthScope(f, []string{f.Version}, "hour", db.Millis(f.Since), db.Millis(f.Until))
	rows, err := s.query(ctx, `
		SELECT hour, kind, SUM(healthy), SUM(errored), SUM(abnormal), SUM(unhandled), SUM(crashed)
		FROM health_buckets WHERE `+where+` GROUP BY hour, kind ORDER BY hour`, args...)
	if err != nil {
		return nil, err
	}
	var out []HealthPoint
	for rows.Next() {
		var (
			hour int64
			kind health.Kind
			c    HealthCounts
		)
		if err := rows.Scan(&hour, &kind, &c[0], &c[1], &c[2], &c[3], &c[4]); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if len(out) == 0 || db.Millis(out[len(out)-1].Hour) != hour {
			out = append(out, HealthPoint{Hour: db.FromMillis(hour)})
		}
		p := &out[len(out)-1]
		if kind == health.Request {
			p.Requests.add(c)
		} else {
			p.Sessions.add(c)
		}
	}
	return out, closeRows(rows)
}

// ReleaseDeploys lists when a project's release went out, newest first.
func (s *Store) ReleaseDeploys(ctx context.Context, projectID int64, version string) ([]Deploy, error) {
	rows, err := s.query(ctx, `
		SELECT d.id, d.environment, COALESCE(d.name, ''), COALESCE(d.url, ''), d.started_at, d.finished_at
		FROM deploys d JOIN releases r ON r.id = d.release_id
		WHERE r.project_id = ? AND r.version = ? ORDER BY d.finished_at DESC, d.id DESC`, projectID, version)
	if err != nil {
		return nil, err
	}
	var out []Deploy
	for rows.Next() {
		var (
			d        Deploy
			started  sql.NullInt64
			finished int64
		)
		if err := rows.Scan(&d.ID, &d.Environment, &d.Name, &d.URL, &started, &finished); err != nil {
			_ = rows.Close()
			return nil, err
		}
		d.StartedAt, d.FinishedAt = nullMillis(started), db.FromMillis(finished)
		out = append(out, d)
	}
	return out, closeRows(rows)
}
