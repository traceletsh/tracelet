package store

import (
	"context"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
)

// TagValue is how often an issue's events carried one value of a tag.
type TagValue struct {
	Value       string
	Count       int64
	FirstSeenAt time.Time
	LastSeenAt  time.Time
}

// TagFacet is how an issue's events split over the values of one tag. Environment and
// release count as tags here, though they are kept apart.
type TagFacet struct {
	Key string
	// Values are the most common first, up to the number asked for.
	Values []TagValue
	// Distinct is how many values are kept; Total how many events carried the tag.
	Distinct int64
	Total    int64
	// Capped is set once the key holds as many values as an issue keeps, so newer values
	// went uncounted and the shares are approximate.
	Capped bool
}

// IssueTagFacets returns how the issue's events split over each tag, by key, with each key's
// top values.
func (q *queries) IssueTagFacets(ctx context.Context, issueID int64, top int) ([]TagFacet, error) {
	return q.tagFacets(ctx, issueID, "", top)
}

// IssueTagValues returns up to limit values of one of the issue's tags, most common first.
// A key the issue never saw gives a facet without values.
func (q *queries) IssueTagValues(ctx context.Context, issueID int64, key string, limit int) (TagFacet, error) {
	facets, err := q.tagFacets(ctx, issueID, key, limit)
	if err != nil || len(facets) == 0 {
		return TagFacet{Key: key}, err
	}
	return facets[0], nil
}

func (q *queries) tagFacets(ctx context.Context, issueID int64, key string, top int) ([]TagFacet, error) {
	filter, args := "", []any{issueID, issueID, issueID}
	if key != "" {
		filter = "WHERE tag_key = ?"
		args = append(args, key)
	}
	rows, err := q.query(ctx, `
		SELECT tag_key, tag_value, times_seen, first_seen_at, last_seen_at, distinct_values, total FROM (
			SELECT t.*,
				ROW_NUMBER() OVER (PARTITION BY tag_key ORDER BY times_seen DESC, tag_value) AS pos,
				COUNT(*) OVER (PARTITION BY tag_key) AS distinct_values,
				CAST(SUM(times_seen) OVER (PARTITION BY tag_key) AS BIGINT) AS total
			FROM (
				SELECT 'environment' AS tag_key, environment AS tag_value, times_seen, first_seen_at, last_seen_at
				FROM issue_environments WHERE issue_id = ?
				UNION ALL
				SELECT 'release', release, times_seen, first_seen_at, last_seen_at FROM issue_releases WHERE issue_id = ?
				UNION ALL
				SELECT key, value, times_seen, first_seen_at, last_seen_at FROM issue_tags WHERE issue_id = ?
			) t `+filter+`
		) ranked
		WHERE pos <= ?
		ORDER BY tag_key, pos`, append(args, top)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []TagFacet
	for rows.Next() {
		var (
			k           string
			v           TagValue
			first, last int64
			distinct    int64
			total       int64
		)
		if err := rows.Scan(&k, &v.Value, &v.Count, &first, &last, &distinct, &total); err != nil {
			return nil, err
		}
		v.FirstSeenAt, v.LastSeenAt = db.FromMillis(first), db.FromMillis(last)
		if len(out) == 0 || out[len(out)-1].Key != k {
			out = append(out, TagFacet{
				Key: k, Distinct: distinct, Total: total,
				// Environments and releases are kept whatever their number.
				Capped: k != "environment" && k != "release" && q.maxTagValues >= 0 && distinct >= int64(q.maxTagValues),
			})
		}
		f := &out[len(out)-1]
		f.Values = append(f.Values, v)
	}
	return out, rows.Err()
}
