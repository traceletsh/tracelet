package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/db"
	"github.com/traceletsh/tracelet/internal/logs"
)

// Log is a log record to store for a project.
type Log struct {
	ProjectID  int64
	ReceivedAt time.Time
	logs.Record
}

// StoredLog is a log record as stored, with its row ID.
type StoredLog struct {
	ID int64
	// HasSpans says spans of the record's trace are stored, in any project of its organization.
	// SDKs give every record a trace ID, also when tracing is off or the trace was not sampled.
	HasSpans bool
	Log
}

const logColumns = `project_id, time_ns, severity, severity_text, body, template, pattern, trace_id, span_id,
	service, release, environment, logger, attributes, resource, source, received_at`

const (
	logParams = 17
	// 17 parameters a row keeps a chunk well under SQLite's limit.
	logChunk = 250
)

// InsertLogs stores log records in one transaction. Records of projects deleted since their key
// was looked up are dropped.
func (s *Store) InsertLogs(ctx context.Context, records []Log) error {
	if len(records) == 0 {
		return nil
	}
	ids := []int64{}
	for _, r := range records {
		if !slices.Contains(ids, r.ProjectID) {
			ids = append(ids, r.ProjectID)
		}
	}
	return s.tx(ctx, func(q *queries) error {
		live, err := q.liveProjects(ctx, ids, " FOR KEY SHARE")
		if err != nil {
			return err
		}
		kept := records[:0:0]
		for _, r := range records {
			if live[r.ProjectID] {
				kept = append(kept, r)
			}
		}
		for chunk := range slices.Chunk(kept, logChunk) {
			if err := q.insertLogs(ctx, chunk); err != nil {
				return err
			}
		}
		return nil
	})
}

func (q *queries) insertLogs(ctx context.Context, records []Log) error {
	var b strings.Builder
	b.WriteString(`INSERT INTO logs (` + logColumns + `) VALUES `)
	args := make([]any, 0, len(records)*logParams)
	for i, r := range records {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("(" + placeholders(logParams) + ")")
		attrs := r.Attributes
		if attrs == nil {
			attrs = map[string]any{}
		}
		args = append(args, r.ProjectID, r.Time.UnixNano(), r.Severity, nullString(r.SeverityText), r.Body,
			nullString(r.Template), r.Pattern, nullString(r.TraceID), nullString(r.SpanID), nullString(r.Service),
			nullString(r.Release), nullString(r.Environment), nullString(r.Logger), jsonText(attrs),
			jsonOrNull(len(r.Resource), r.Resource), string(r.Source), db.Millis(r.ReceivedAt))
	}
	_, err := q.exec(ctx, b.String(), args...)
	return err
}

// LogFilter picks log records.
type LogFilter struct {
	ProjectIDs []int64
	Since      time.Time
	Until      time.Time
	// MinSeverity keeps records at least this severe.
	MinSeverity  int
	Environments []string
	Releases     []string
	TraceID      string
	// Span, with TraceID, keeps the records of that span and of every span below it.
	Span    string
	Pattern string
	Query   logs.Query
	// Oldest lists the earliest records first, as a trace reads.
	Oldest bool
	Cursor string
	Limit  int
}

// logFields are the query keys that name a column rather than an attribute.
var logFields = map[string]string{
	"release": "release", "environment": "environment", "logger": "logger", "service": "service",
	"trace": "trace_id", "span": "span_id", "template": "template",
}

func (f LogFilter) where() (string, []any) {
	where := []string{"project_id IN (" + placeholders(len(f.ProjectIDs)) + ")"}
	args := []any{}
	for _, id := range f.ProjectIDs {
		args = append(args, id)
	}
	if !f.Since.IsZero() {
		where = append(where, "time_ns >= ?")
		args = append(args, f.Since.UnixNano())
	}
	if !f.Until.IsZero() {
		where = append(where, "time_ns < ?")
		args = append(args, f.Until.UnixNano())
	}
	if f.MinSeverity > 0 {
		where = append(where, "severity >= ?")
		args = append(args, f.MinSeverity)
	}
	in := func(column string, values []string) {
		if len(values) == 0 {
			return
		}
		where = append(where, column+" IN ("+placeholders(len(values))+")")
		for _, v := range values {
			args = append(args, v)
		}
	}
	in("environment", f.Environments)
	in("release", f.Releases)
	if f.TraceID != "" {
		where = append(where, "trace_id = ?")
		args = append(args, f.TraceID)
		if f.Span != "" {
			where = append(where, `span_id IN (
				WITH RECURSIVE tree(id) AS (
					SELECT ?
					UNION
					SELECT s.span_id FROM spans s JOIN tree ON s.parent_span_id = tree.id WHERE s.trace_id = ?
				)
				SELECT id FROM tree)`)
			args = append(args, f.Span, f.TraceID)
		}
	}
	if f.Pattern != "" {
		where = append(where, "pattern = ?")
		args = append(args, f.Pattern)
	}
	for _, w := range f.Query.Words {
		where = append(where, `lower(body) LIKE ? ESCAPE '\'`)
		args = append(args, "%"+likeEscaper.Replace(strings.ToLower(w))+"%")
	}
	for _, t := range f.Query.Terms {
		key := strings.ToLower(t.Key)
		if column, ok := logFields[key]; ok {
			value := t.Value
			if column == "trace_id" || column == "span_id" {
				value = strings.ToLower(strings.ReplaceAll(value, "-", ""))
			}
			where = append(where, column+" = ?")
			args = append(args, value)
			continue
		}
		if key == "level" {
			if l, ok := logs.ParseLevel(t.Value); ok {
				where = append(where, "severity BETWEEN ? AND ?")
				args = append(args, l.Severity(), l.Severity()+3)
				continue
			}
		}
		// A message's parameters are attributes too, so order_id:42 finds "Order {order_id} placed".
		cond, a := attributeMatch(t.Key, t.Value)
		param, pa := attributeMatch(messageParameter+t.Key, t.Value)
		where = append(where, "("+cond+" OR "+param+")")
		args = append(append(args, a...), pa...)
	}
	return strings.Join(where, " AND "), args
}

// messageParameter prefixes the attributes that hold a message's parameters.
const messageParameter = "message.parameter."

// attributeMatch matches an attribute's value in the stored JSON text, which works alike on
// every database. Attributes are flat and written by encoding/json, so a key is always preceded
// by { or , and its value followed by , or }; inside a string they would be escaped. Like words,
// it ignores case: LIKE does on SQLite and does not on Postgres, so both sides are lowercased.
func attributeMatch(key, value string) (string, []any) {
	k, _ := json.Marshal(key)
	v, _ := json.Marshal(value)
	values := []string{string(v)}
	if isJSONScalar(value) {
		values = append(values, value)
	}
	var (
		conds []string
		args  []any
	)
	for _, val := range values {
		for _, before := range []string{"{", ","} {
			for _, after := range []string{",", "}"} {
				conds = append(conds, `lower(attributes) LIKE ? ESCAPE '\'`)
				args = append(args, "%"+likeEscaper.Replace(strings.ToLower(before+string(k)+":"+val+after))+"%")
			}
		}
	}
	return "(" + strings.Join(conds, " OR ") + ")", args
}

func isJSONScalar(s string) bool {
	switch s {
	case "true", "false", "null":
		return true
	}
	if _, err := strconv.ParseFloat(s, 64); err != nil {
		return false
	}
	return json.Valid([]byte(s))
}

type LogPage struct {
	Logs       []StoredLog
	NextCursor string
}

// Logs lists records newest first, or oldest first, with the filter's cursor.
func (q *queries) Logs(ctx context.Context, f LogFilter) (LogPage, error) {
	var page LogPage
	if len(f.ProjectIDs) == 0 {
		return page, nil
	}
	where, args := f.where()
	order, cmp := "DESC", "<"
	if f.Oldest {
		order, cmp = "ASC", ">"
	}
	if f.Cursor != "" {
		t, id, ok := parseTraceCursor(f.Cursor)
		if !ok {
			return page, ErrBadCursor
		}
		where += " AND (time_ns " + cmp + " ? OR (time_ns = ? AND id " + cmp + " ?))"
		args = append(args, t, t, id)
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	args = append(args, limit+1)
	rows, err := q.query(ctx, `
		SELECT id, `+logColumns+`,
			trace_id IS NOT NULL AND EXISTS (
				SELECT 1 FROM spans s
				JOIN projects sp ON sp.id = s.project_id
				JOIN projects lp ON lp.organization_id = sp.organization_id
				WHERE s.trace_id = logs.trace_id AND lp.id = logs.project_id)
		FROM logs
		WHERE `+where+`
		ORDER BY time_ns `+order+`, id `+order+`
		LIMIT ?`, args...)
	if err != nil {
		return page, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			l                                                         StoredLog
			severityText, template, traceID, spanID, service, release sql.NullString
			environment, logger, resource                             sql.NullString
			attrs, source                                             string
			t, received                                               int64
		)
		if err := rows.Scan(&l.ID, &l.ProjectID, &t, &l.Severity, &severityText, &l.Body, &template, &l.Pattern,
			&traceID, &spanID, &service, &release, &environment, &logger, &attrs, &resource, &source, &received, &l.HasSpans); err != nil {
			return page, err
		}
		l.Time, l.ReceivedAt = time.Unix(0, t).UTC(), db.FromMillis(received)
		l.SeverityText, l.Template, l.TraceID, l.SpanID = severityText.String, template.String, traceID.String, spanID.String
		l.Service, l.Release, l.Environment, l.Logger = service.String, release.String, environment.String, logger.String
		l.Source = logs.Source(source)
		_ = json.Unmarshal([]byte(attrs), &l.Attributes)
		if resource.Valid {
			_ = json.Unmarshal([]byte(resource.String), &l.Resource)
		}
		page.Logs = append(page.Logs, l)
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	if len(page.Logs) > limit {
		page.Logs = page.Logs[:limit]
		last := page.Logs[limit-1]
		page.NextCursor = strconv.FormatInt(last.Time.UnixNano(), 10) + ":" + strconv.FormatInt(last.ID, 10)
	}
	return page, nil
}

// HasLogs says whether any of the projects has a stored record, whenever it was written.
func (q *queries) HasLogs(ctx context.Context, projectIDs []int64) (bool, error) {
	if len(projectIDs) == 0 {
		return false, nil
	}
	args := make([]any, len(projectIDs))
	for i, id := range projectIDs {
		args[i] = id
	}
	var one int
	err := q.queryRow(ctx, `SELECT 1 FROM logs WHERE project_id IN (`+placeholders(len(projectIDs))+`) LIMIT 1`, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// LogBucket counts the records of one bucket of time by level, least severe first.
type LogBucket struct {
	Start  time.Time
	Counts [6]int64
}

// LogVolume counts records per bucket of time and level. Buckets without records are left out.
func (q *queries) LogVolume(ctx context.Context, f LogFilter, bucket time.Duration) ([]LogBucket, error) {
	if len(f.ProjectIDs) == 0 || bucket <= 0 {
		return nil, nil
	}
	where, args := f.where()
	rows, err := q.query(ctx, `
		SELECT time_ns / ? AS b, (severity - 1) / 4 AS l, COUNT(*) FROM logs
		WHERE `+where+`
		GROUP BY b, l ORDER BY b`, append([]any{int64(bucket)}, args...)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []LogBucket
	for rows.Next() {
		var b, l, n int64
		if err := rows.Scan(&b, &l, &n); err != nil {
			return nil, err
		}
		start := time.Unix(0, b*int64(bucket)).UTC()
		if len(out) == 0 || !out[len(out)-1].Start.Equal(start) {
			out = append(out, LogBucket{Start: start})
		}
		out[len(out)-1].Counts[min(max(l, 0), 5)] += n
	}
	return out, rows.Err()
}

// LogPattern is a group of records with the same message.
type LogPattern struct {
	ProjectID   int64
	Pattern     string
	Count       int64
	MaxSeverity int
	LastSeen    time.Time
	// Sample is one of the group's messages, as written.
	Sample string
	// Series counts the group's records per bucket of time; buckets without any are left out.
	Series []LogCount
}

type LogCount struct {
	Start time.Time
	Count int64
}

// LogPatterns returns the most frequent patterns, with their counts per bucket of time.
func (q *queries) LogPatterns(ctx context.Context, f LogFilter, limit int, bucket time.Duration) ([]LogPattern, error) {
	if len(f.ProjectIDs) == 0 {
		return nil, nil
	}
	where, args := f.where()
	rows, err := q.query(ctx, `
		SELECT project_id, pattern, COUNT(*), MAX(severity), MAX(time_ns), MAX(body) FROM logs
		WHERE `+where+`
		GROUP BY project_id, pattern
		ORDER BY COUNT(*) DESC, MAX(time_ns) DESC
		LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	var out []LogPattern
	for rows.Next() {
		var (
			p    LogPattern
			last int64
		)
		if err := rows.Scan(&p.ProjectID, &p.Pattern, &p.Count, &p.MaxSeverity, &last, &p.Sample); err != nil {
			_ = rows.Close()
			return nil, err
		}
		p.LastSeen = time.Unix(0, last).UTC()
		out = append(out, p)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	if len(out) == 0 || bucket <= 0 {
		return out, nil
	}
	index := map[string]int{}
	conds := make([]string, 0, len(out))
	sargs := append([]any{int64(bucket)}, args...)
	for i, p := range out {
		index[strconv.FormatInt(p.ProjectID, 10)+"\x00"+p.Pattern] = i
		conds = append(conds, "(project_id = ? AND pattern = ?)")
		sargs = append(sargs, p.ProjectID, p.Pattern)
	}
	rows, err = q.query(ctx, `
		SELECT project_id, pattern, time_ns / ? AS b, COUNT(*) FROM logs
		WHERE `+where+` AND (`+strings.Join(conds, " OR ")+`)
		GROUP BY project_id, pattern, b ORDER BY b`, sargs...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			projectID, b, n int64
			pattern         string
		)
		if err := rows.Scan(&projectID, &pattern, &b, &n); err != nil {
			return nil, err
		}
		if i, ok := index[strconv.FormatInt(projectID, 10)+"\x00"+pattern]; ok {
			out[i].Series = append(out[i].Series, LogCount{Start: time.Unix(0, b*int64(bucket)).UTC(), Count: n})
		}
	}
	return out, rows.Err()
}

// ApplyLogRetention deletes log records each organization no longer keeps: those received more
// than its log retention, or defaultDays, ago. It returns how many it deleted.
func (s *Store) ApplyLogRetention(ctx context.Context, defaultDays int) (int64, error) {
	orgs, err := s.retentionDays(ctx, retainLogs, defaultDays)
	if err != nil {
		return 0, err
	}
	var total int64
	now := s.now()
	for orgID, days := range orgs {
		cutoff := db.Millis(now.Add(-time.Duration(days) * 24 * time.Hour))
		n, err := s.deleteChunks(ctx, `
			DELETE FROM logs WHERE id IN (
				SELECT l.id FROM logs l JOIN projects p ON p.id = l.project_id
				WHERE p.organization_id = ? AND l.received_at < ? LIMIT ?)`, orgID, cutoff)
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}
