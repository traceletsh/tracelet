package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/db"
	"github.com/traceletsh/tracelet/internal/span"
)

// Span is a span to store for a project.
type Span struct {
	ProjectID  int64
	ReceivedAt time.Time
	span.Span
}

// StoredSpan is a span as stored, with its row ID.
type StoredSpan struct {
	ID int64
	Span
}

// 22 parameters a row keeps a chunk well under SQLite's limit.
const spanChunk = 200

const spanColumns = `project_id, trace_id, span_id, parent_span_id, segment_id, is_segment, name, kind, op,
	status_code, status_message, start_ns, duration_ns, service, release, environment, attributes, events,
	links, resource, source, received_at`

// InsertSpans stores spans in one transaction. Spans already stored, such as from an SDK that
// sent them again, and spans of projects deleted since their key was looked up are dropped.
func (s *Store) InsertSpans(ctx context.Context, spans []Span) error {
	if len(spans) == 0 {
		return nil
	}
	ids := []int64{}
	for _, sp := range spans {
		if !slices.Contains(ids, sp.ProjectID) {
			ids = append(ids, sp.ProjectID)
		}
	}
	return s.tx(ctx, func(q *queries) error {
		// A key share lock only keeps the projects from being deleted, so it does not wait for
		// event batches, which update the same rows.
		live, err := q.liveProjects(ctx, ids, " FOR KEY SHARE")
		if err != nil {
			return err
		}
		kept := spans[:0:0]
		for _, sp := range spans {
			if live[sp.ProjectID] {
				kept = append(kept, sp)
			}
		}
		for chunk := range slices.Chunk(kept, spanChunk) {
			if err := q.insertSpans(ctx, chunk); err != nil {
				return err
			}
		}
		return q.fillSegments(ctx, kept)
	})
}

// maxSegmentDepth bounds how many levels of a trace one batch fills in segments for.
const maxSegmentDepth = 32

// fillSegments gives spans that arrived without their segment the segment of their parent,
// once the parent is stored. OTLP exporters send a service's spans in batches as they end, so
// a span can come before the parent that leads to its segment, or after it.
func (q *queries) fillSegments(ctx context.Context, spans []Span) error {
	traces := []string{}
	for _, sp := range spans {
		if sp.Source == span.SourceOTLP && !slices.Contains(traces, sp.TraceID) {
			traces = append(traces, sp.TraceID)
		}
	}
	for chunk := range slices.Chunk(traces, spanChunk) {
		args := make([]any, len(chunk))
		for i, t := range chunk {
			args[i] = t
		}
		for range maxSegmentDepth {
			res, err := q.exec(ctx, `
				UPDATE spans SET segment_id = (
					SELECT p.segment_id FROM spans p
					WHERE p.trace_id = spans.trace_id AND p.span_id = spans.parent_span_id AND p.project_id = spans.project_id)
				WHERE segment_id IS NULL AND trace_id IN (`+placeholders(len(chunk))+`) AND EXISTS (
					SELECT 1 FROM spans p
					WHERE p.trace_id = spans.trace_id AND p.span_id = spans.parent_span_id AND p.project_id = spans.project_id
						AND p.segment_id IS NOT NULL)`, args...)
			if err != nil {
				return err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return err
			}
			if n == 0 {
				break
			}
		}
	}
	return nil
}

func (q *queries) insertSpans(ctx context.Context, spans []Span) error {
	var b strings.Builder
	b.WriteString(`INSERT INTO spans (` + spanColumns + `) VALUES `)
	args := make([]any, 0, len(spans)*22)
	for i, sp := range spans {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("(" + placeholders(22) + ")")
		attrs := sp.Attributes
		if attrs == nil {
			attrs = map[string]any{}
		}
		args = append(args, sp.ProjectID, sp.TraceID, sp.SpanID, nullString(sp.ParentSpanID),
			nullString(sp.SegmentID), sp.IsSegment, sp.Name, string(sp.Kind), nullString(sp.Op),
			string(sp.Status), nullString(sp.StatusMessage), sp.Start.UnixNano(), int64(sp.Duration),
			nullString(sp.Service), nullString(sp.Release), nullString(sp.Environment), jsonText(attrs),
			jsonOrNull(len(sp.Events), sp.Events), jsonOrNull(len(sp.Links), sp.Links),
			jsonOrNull(len(sp.Resource), sp.Resource), string(sp.Source), db.Millis(sp.ReceivedAt))
	}
	b.WriteString(` ON CONFLICT (trace_id, span_id, project_id) DO NOTHING`)
	_, err := q.exec(ctx, b.String(), args...)
	return err
}

func jsonText(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func jsonOrNull(n int, v any) sql.NullString {
	if n == 0 {
		return sql.NullString{}
	}
	return sql.NullString{String: jsonText(v), Valid: true}
}

// TraceSort orders a list of traces.
type TraceSort string

const (
	SortTraceStart    TraceSort = "start"
	SortTraceDuration TraceSort = "duration"
)

func (s TraceSort) Valid() bool { return s == SortTraceStart || s == SortTraceDuration }

// TraceFilter picks segments to list: one row per service's part of a trace, such as a Sentry
// transaction.
type TraceFilter struct {
	ProjectIDs   []int64
	Since        time.Time
	Query        string
	MinDuration  time.Duration
	Status       span.Status
	Environments []string
	Releases     []string
	Sort         TraceSort
	Cursor       string
	Limit        int
}

type TraceSegment struct {
	ID            int64
	ProjectID     int64
	TraceID       string
	SpanID        string
	Name          string
	Op            string
	Kind          span.Kind
	Status        span.Status
	StatusMessage string
	Start         time.Time
	Duration      time.Duration
	Service       string
	Release       string
	Environment   string
	// Spans counts the segment's spans, itself included; Errors counts the error events that
	// happened in them.
	Spans  int64
	Errors int64
}

type TraceSegmentPage struct {
	Segments   []TraceSegment
	NextCursor string
}

// TraceSegments lists segments newest first, or longest first, with the filter's cursor.
func (q *queries) TraceSegments(ctx context.Context, f TraceFilter) (TraceSegmentPage, error) {
	var page TraceSegmentPage
	if len(f.ProjectIDs) == 0 {
		return page, nil
	}
	column := "s.start_ns"
	if f.Sort == SortTraceDuration {
		column = "s.duration_ns"
	}
	where := []string{"s.is_segment", "s.project_id IN (" + placeholders(len(f.ProjectIDs)) + ")"}
	args := []any{}
	for _, id := range f.ProjectIDs {
		args = append(args, id)
	}
	if !f.Since.IsZero() {
		where = append(where, "s.start_ns >= ?")
		args = append(args, f.Since.UnixNano())
	}
	if f.MinDuration > 0 {
		where = append(where, "s.duration_ns >= ?")
		args = append(args, int64(f.MinDuration))
	}
	if f.Status != "" {
		where = append(where, "s.status_code = ?")
		args = append(args, string(f.Status))
	}
	if len(f.Environments) > 0 {
		where = append(where, "s.environment IN ("+placeholders(len(f.Environments))+")")
		for _, v := range f.Environments {
			args = append(args, v)
		}
	}
	if len(f.Releases) > 0 {
		where = append(where, "s.release IN ("+placeholders(len(f.Releases))+")")
		for _, v := range f.Releases {
			args = append(args, v)
		}
	}
	if text := strings.TrimSpace(f.Query); text != "" {
		where = append(where, `lower(s.name) LIKE ? ESCAPE '\'`)
		args = append(args, "%"+likeEscaper.Replace(strings.ToLower(text))+"%")
	}
	if f.Cursor != "" {
		value, id, ok := parseTraceCursor(f.Cursor)
		if !ok {
			return page, ErrBadCursor
		}
		where = append(where, "("+column+" < ? OR ("+column+" = ? AND s.id < ?))")
		args = append(args, value, value, id)
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	args = append(args, limit+1)
	rows, err := q.query(ctx, `
		SELECT s.id, s.project_id, s.trace_id, s.span_id, s.name, s.op, s.kind, s.status_code,
			s.status_message, s.start_ns, s.duration_ns, s.service, s.release, s.environment,
			(SELECT COUNT(*) FROM spans c
				WHERE c.trace_id = s.trace_id AND c.project_id = s.project_id AND c.segment_id = s.span_id),
			(SELECT COUNT(*) FROM events e
				WHERE e.trace_id = s.trace_id AND e.project_id = s.project_id AND e.span_id IN (
					SELECT c.span_id FROM spans c
					WHERE c.trace_id = s.trace_id AND c.project_id = s.project_id AND c.segment_id = s.span_id))
		FROM spans s
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY `+column+` DESC, s.id DESC
		LIMIT ?`, args...)
	if err != nil {
		return page, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			t                                          TraceSegment
			op, message, service, release, environment sql.NullString
			start, duration                            int64
		)
		if err := rows.Scan(&t.ID, &t.ProjectID, &t.TraceID, &t.SpanID, &t.Name, &op, &t.Kind, &t.Status,
			&message, &start, &duration, &service, &release, &environment, &t.Spans, &t.Errors); err != nil {
			return page, err
		}
		t.Op, t.StatusMessage, t.Service = op.String, message.String, service.String
		t.Release, t.Environment = release.String, environment.String
		t.Start, t.Duration = time.Unix(0, start).UTC(), time.Duration(duration)
		page.Segments = append(page.Segments, t)
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	if len(page.Segments) > limit {
		page.Segments = page.Segments[:limit]
		last := page.Segments[limit-1]
		value := last.Start.UnixNano()
		if f.Sort == SortTraceDuration {
			value = int64(last.Duration)
		}
		page.NextCursor = strconv.FormatInt(value, 10) + ":" + strconv.FormatInt(last.ID, 10)
	}
	return page, nil
}

func parseTraceCursor(c string) (value, id int64, ok bool) {
	v, i, found := strings.Cut(c, ":")
	if !found {
		return 0, 0, false
	}
	value, err1 := strconv.ParseInt(v, 10, 64)
	id, err2 := strconv.ParseInt(i, 10, 64)
	return value, id, err1 == nil && err2 == nil
}

// TraceSpans returns up to limit spans of a trace in the given projects, earliest first.
func (q *queries) TraceSpans(ctx context.Context, projectIDs []int64, traceID string, limit int) ([]StoredSpan, error) {
	if len(projectIDs) == 0 {
		return nil, nil
	}
	args := []any{traceID}
	for _, id := range projectIDs {
		args = append(args, id)
	}
	args = append(args, limit)
	rows, err := q.query(ctx, `
		SELECT id, `+spanColumns+` FROM spans
		WHERE trace_id = ? AND project_id IN (`+placeholders(len(projectIDs))+`)
		ORDER BY start_ns, id LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []StoredSpan
	for rows.Next() {
		var (
			s                                                   StoredSpan
			parent, segment, op, message, service, release, env sql.NullString
			attrs                                               string
			events, links, resource                             sql.NullString
			start, duration, received                           int64
			kind, status, source                                string
		)
		if err := rows.Scan(&s.ID, &s.ProjectID, &s.TraceID, &s.SpanID, &parent, &segment, &s.IsSegment,
			&s.Name, &kind, &op, &status, &message, &start, &duration, &service, &release, &env, &attrs,
			&events, &links, &resource, &source, &received); err != nil {
			return nil, err
		}
		s.ParentSpanID, s.SegmentID, s.Op, s.StatusMessage = parent.String, segment.String, op.String, message.String
		s.Service, s.Release, s.Environment = service.String, release.String, env.String
		s.Kind, s.Status, s.Source = span.Kind(kind), span.Status(status), span.Source(source)
		s.Start, s.Duration, s.ReceivedAt = time.Unix(0, start).UTC(), time.Duration(duration), db.FromMillis(received)
		_ = json.Unmarshal([]byte(attrs), &s.Attributes)
		if events.Valid {
			_ = json.Unmarshal([]byte(events.String), &s.Events)
		}
		if links.Valid {
			_ = json.Unmarshal([]byte(links.String), &s.Links)
		}
		if resource.Valid {
			_ = json.Unmarshal([]byte(resource.String), &s.Resource)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// TraceError is an error event that happened during a trace.
type TraceError struct {
	EventID     string
	ProjectID   int64
	IssueID     int64
	IssueNumber int64
	SpanID      string
	Title       string
	Level       string
	Timestamp   time.Time
}

// TraceErrors returns up to limit error events of a trace in the given projects, earliest first.
func (q *queries) TraceErrors(ctx context.Context, projectIDs []int64, traceID string, limit int) ([]TraceError, error) {
	if len(projectIDs) == 0 {
		return nil, nil
	}
	args := []any{traceID}
	for _, id := range projectIDs {
		args = append(args, id)
	}
	args = append(args, limit)
	rows, err := q.query(ctx, `
		SELECT e.event_id, e.project_id, e.issue_id, i.number, e.span_id, e.title, e.level, e.timestamp
		FROM events e JOIN issues i ON i.id = e.issue_id
		WHERE e.trace_id = ? AND e.project_id IN (`+placeholders(len(projectIDs))+`)
		ORDER BY e.timestamp, e.id LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []TraceError
	for rows.Next() {
		var (
			e      TraceError
			spanID sql.NullString
			ts     int64
		)
		if err := rows.Scan(&e.EventID, &e.ProjectID, &e.IssueID, &e.IssueNumber, &spanID, &e.Title, &e.Level, &ts); err != nil {
			return nil, err
		}
		e.SpanID, e.Timestamp = spanID.String, db.FromMillis(ts)
		out = append(out, e)
	}
	return out, rows.Err()
}

// ApplyTraceRetention deletes spans each organization no longer keeps: those received more
// than its trace retention, or defaultDays, ago. It returns how many it deleted.
func (s *Store) ApplyTraceRetention(ctx context.Context, defaultDays int) (int64, error) {
	orgs, err := s.retentionDays(ctx, retainTraces, defaultDays)
	if err != nil {
		return 0, err
	}
	var total int64
	now := s.now()
	for orgID, days := range orgs {
		cutoff := db.Millis(now.Add(-time.Duration(days) * 24 * time.Hour))
		n, err := s.deleteChunks(ctx, `
			DELETE FROM spans WHERE id IN (
				SELECT s.id FROM spans s JOIN projects p ON p.id = s.project_id
				WHERE p.organization_id = ? AND s.received_at < ? LIMIT ?)`, orgID, cutoff)
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}
