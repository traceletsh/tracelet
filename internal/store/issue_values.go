package store

import (
	"cmp"
	"context"
	"strings"

	"github.com/tracelet-sh/tracelet/internal/db"
)

// valueSeen is how many events of a batch had a value, and when.
type valueSeen struct {
	seenRange
	n int64
}

type tagPair struct{ key, value string }

func compareTagPair(a, b tagPair) int {
	return cmp.Or(strings.Compare(a.key, b.key), strings.Compare(a.value, b.value))
}

func see[K comparable](m map[K]*valueSeen, k K, at int64) {
	v := m[k]
	if v == nil {
		v = &valueSeen{}
		m[k] = v
	}
	v.add(at)
	v.n++
}

func sortedValues[K comparable](m map[K]*valueSeen, cmpFn func(a, b K) int) []K {
	keys := make([]K, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return sortKeys(keys, cmpFn)
}

// touchIssueValues records the environments, releases and tag values the events were seen
// with, so the issue can be found by them and show how its events split.
func (q *queries) touchIssueValues(ctx context.Context, issueID int64, events []NewEvent) error {
	envs := map[string]*valueSeen{}
	releases := map[string]*valueSeen{}
	tags := map[tagPair]*valueSeen{}
	for _, e := range events {
		at := db.Millis(e.Timestamp)
		if e.Environment != "" {
			see(envs, e.Environment, at)
		}
		if e.Release != "" {
			see(releases, e.Release, at)
		}
		for k, v := range e.Tags {
			see(tags, tagPair{k, v}, at)
		}
	}
	for _, env := range sortedValues(envs, strings.Compare) {
		if err := q.countIssueValue(ctx, "issue_environments", "environment", issueID, env, envs[env]); err != nil {
			return err
		}
	}
	for _, rel := range sortedValues(releases, strings.Compare) {
		if err := q.countIssueValue(ctx, "issue_releases", "release", issueID, rel, releases[rel]); err != nil {
			return err
		}
	}
	return q.countIssueTags(ctx, issueID, tags)
}

// countIssueValue adds a batch's events to an issue's count for one environment or release.
func (q *queries) countIssueValue(ctx context.Context, table, column string, issueID int64, value string, s *valueSeen) error {
	_, err := q.exec(ctx, `
		INSERT INTO `+table+` (issue_id, `+column+`, times_seen, first_seen_at, last_seen_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (issue_id, `+column+`) DO UPDATE SET
			times_seen = `+table+`.times_seen + excluded.times_seen,
			first_seen_at = CASE WHEN excluded.first_seen_at < `+table+`.first_seen_at THEN excluded.first_seen_at ELSE `+table+`.first_seen_at END,
			last_seen_at = CASE WHEN excluded.last_seen_at > `+table+`.last_seen_at THEN excluded.last_seen_at ELSE `+table+`.last_seen_at END`,
		issueID, value, s.n, s.first, s.last)
	return err
}

// countIssueTags adds a batch's events to an issue's tag values. A key that already has
// maxTagValues values takes no new ones, as with ids unique to each event, which would make
// the index as large as the events without telling anyone anything. A negative maxTagValues
// keeps every value.
func (q *queries) countIssueTags(ctx context.Context, issueID int64, tags map[tagPair]*valueSeen) error {
	valuesOf := map[string]int{}
	for _, t := range sortedValues(tags, compareTagPair) {
		s := tags[t]
		res, err := q.exec(ctx, `
			UPDATE issue_tags SET times_seen = times_seen + ?,
				first_seen_at = CASE WHEN ? < first_seen_at THEN ? ELSE first_seen_at END,
				last_seen_at = CASE WHEN ? > last_seen_at THEN ? ELSE last_seen_at END
			WHERE issue_id = ? AND key = ? AND value = ?`,
			s.n, s.first, s.first, s.last, s.last, issueID, t.key, t.value)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		known, ok := valuesOf[t.key]
		if !ok && q.maxTagValues >= 0 {
			err := q.writeRow(ctx, `SELECT count(*) FROM issue_tags WHERE issue_id = ? AND key = ?`, issueID, t.key).Scan(&known)
			if err != nil {
				return err
			}
		}
		if q.maxTagValues >= 0 && known >= q.maxTagValues {
			valuesOf[t.key] = known
			continue
		}
		_, err = q.exec(ctx, `
			INSERT INTO issue_tags (issue_id, key, value, times_seen, first_seen_at, last_seen_at) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (issue_id, key, value) DO NOTHING`, issueID, t.key, t.value, s.n, s.first, s.last)
		if err != nil {
			return err
		}
		valuesOf[t.key] = known + 1
	}
	return nil
}
