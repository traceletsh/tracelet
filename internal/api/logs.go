package api

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/logs"
	"github.com/traceletsh/tracelet/internal/span"
	"github.com/traceletsh/tracelet/internal/store"
)

const (
	logPageSize    = 100
	maxLogPageSize = 1000
	maxLogPatterns = 50
	// maxLogWindow bounds a custom time range.
	maxLogWindow = 31 * 24 * time.Hour
	// volumeBuckets and patternBuckets are about how many bars a chart and a pattern's trend get.
	volumeBuckets  = 60
	patternBuckets = 24
)

// logPeriods are the time ranges a log search can cover, in hours.
var logPeriods = map[string]int{"1h": 1, "24h": 24, "7d": 7 * 24, "14d": 14 * 24}

// bucketSizes are the steps a chart of logs counts by, the smallest that keeps it near its size.
var bucketSizes = []time.Duration{
	time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour,
	3 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour,
}

func bucketFor(window time.Duration, target int) time.Duration {
	for _, b := range bucketSizes {
		if window/b <= time.Duration(target) {
			return b
		}
	}
	return bucketSizes[len(bucketSizes)-1]
}

// logSearch is a log search as the API reads it: the store's filter and the projects it may see.
type logSearch struct {
	filter   store.LogFilter
	projects map[int64]store.Project
	// window is the time range searched; zero when the search follows a trace instead.
	since, until time.Time
}

func (a *API) logSearch(r *http.Request, m store.Membership) (logSearch, error) {
	params := r.URL.Query()
	f := fieldErrors{}
	s := logSearch{filter: store.LogFilter{
		Cursor:  params.Get("cursor"),
		Pattern: params.Get("pattern"),
		Oldest:  params.Get("order") == "oldest",
		Limit:   logPageSize,
	}}
	if o := params.Get("order"); o != "" && o != "oldest" && o != "newest" {
		f["order"] = "Must be newest or oldest."
	}
	query := strings.TrimSpace(params.Get("query"))
	if len([]rune(query)) > maxQueryLength {
		f["query"] = "Must be at most " + strconv.Itoa(maxQueryLength) + " characters."
	}
	s.filter.Query = logs.ParseQuery(query)
	if len(s.filter.Pattern) > 4*logs.MaxPatternLength {
		f["pattern"] = "Is too long."
	}
	if v := params.Get("level"); v != "" {
		if l, ok := logs.ParseLevel(v); ok {
			s.filter.MinSeverity = l.Severity()
		} else {
			f["level"] = "Must be trace, debug, info, warn, error or fatal."
		}
	}
	if v := params.Get("trace"); v != "" {
		if id, ok := span.TraceID(v); ok {
			s.filter.TraceID = id
		} else {
			f["trace"] = "Must be a trace ID of 32 hex digits."
		}
	}
	if v := params.Get("span"); v != "" {
		id, ok := span.SpanID(v)
		s.filter.Span = id
		if !ok || s.filter.TraceID == "" {
			f["span"] = "Must be a span ID of 16 hex digits, given with trace."
		}
	}
	if v := params.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLogPageSize {
			f["limit"] = "Must be between 1 and " + strconv.Itoa(maxLogPageSize) + "."
		}
		s.filter.Limit = n
	}
	s.since, s.until = a.logWindow(params, s.filter.TraceID != "", f)
	s.filter.Since, s.filter.Until = s.since, s.until
	s.filter.Environments = scopeValues(params["environment"], "environment", f)
	s.filter.Releases = scopeValues(params["release"], "release", f)
	projects, ids, err := a.projectsNamed(r, m, params["project"], f)
	if err != nil {
		return s, err
	}
	if err := f.err(); err != nil {
		return s, err
	}
	s.projects = map[int64]store.Project{}
	for _, p := range projects {
		s.projects[p.ID] = p
		if len(params["project"]) == 0 {
			ids = append(ids, p.ID)
		}
	}
	s.filter.ProjectIDs = ids
	return s, nil
}

// logWindow reads the time range: since and until, else a period ending now. A search for a
// trace's logs has none unless it asks, as a trace can be older than any period.
func (a *API) logWindow(params map[string][]string, trace bool, f fieldErrors) (since, until time.Time) {
	get := func(k string) string {
		if v := params[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	parse := func(k string) time.Time {
		v := get(k)
		if v == "" {
			return time.Time{}
		}
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			f[k] = "Must be a time such as 2026-12-30T09:00:00Z."
		}
		return t.UTC()
	}
	since, until = parse("since"), parse("until")
	if !since.IsZero() || !until.IsZero() {
		if since.IsZero() || until.IsZero() || !until.After(since) || until.Sub(since) > maxLogWindow {
			f["until"] = "Give since and until, at most 31 days apart, until after since."
		}
		return since, until
	}
	period := get("period")
	if period == "" {
		if trace {
			return time.Time{}, time.Time{}
		}
		period = "24h"
	}
	hours, ok := logPeriods[period]
	if !ok {
		f["period"] = "Must be 1h, 24h, 7d or 14d."
		return time.Time{}, time.Time{}
	}
	now := a.now().UTC()
	return now.Add(-time.Duration(hours) * time.Hour), now
}

type logJSON struct {
	ID           int64            `json:"id"`
	Time         time.Time        `json:"time"`
	Level        logs.Level       `json:"level"`
	Severity     int              `json:"severity"`
	SeverityText *string          `json:"severity_text"`
	Body         string           `json:"body"`
	Template     *string          `json:"template"`
	Pattern      string           `json:"pattern"`
	TraceID      *string          `json:"trace_id"`
	SpanID       *string          `json:"span_id"`
	HasSpans     bool             `json:"has_spans"`
	Service      *string          `json:"service"`
	Release      *string          `json:"release"`
	Environment  *string          `json:"environment"`
	Logger       *string          `json:"logger"`
	Attributes   map[string]any   `json:"attributes"`
	Resource     map[string]any   `json:"resource"`
	Source       logs.Source      `json:"source"`
	Project      issueProjectJSON `json:"project"`
}

type logPageJSON struct {
	Logs       []logJSON `json:"logs"`
	NextCursor *string   `json:"next_cursor"`
}

func logProject(p store.Project) issueProjectJSON {
	return issueProjectJSON{ID: p.ID, Slug: p.Slug, Name: p.Name, Platform: p.Platform}
}

func (a *API) listLogs(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	s, err := a.logSearch(r, m)
	if err != nil {
		return err
	}
	page, err := a.logs.Logs(r.Context(), s.filter)
	if errors.Is(err, store.ErrBadCursor) {
		return invalid(fieldErrors{"cursor": "This page no longer exists; start from the first page."})
	}
	if err != nil {
		return err
	}
	out := logPageJSON{Logs: make([]logJSON, 0, len(page.Logs)), NextCursor: optional(page.NextCursor)}
	for _, l := range page.Logs {
		attrs := l.Attributes
		if attrs == nil {
			attrs = map[string]any{}
		}
		out.Logs = append(out.Logs, logJSON{
			ID: l.ID, Time: l.Time, Level: l.Level(), Severity: l.Severity, SeverityText: optional(l.SeverityText),
			Body: l.Body, Template: optional(l.Template), Pattern: l.Pattern, TraceID: optional(l.TraceID),
			SpanID: optional(l.SpanID), HasSpans: l.HasSpans, Service: optional(l.Service), Release: optional(l.Release),
			Environment: optional(l.Environment), Logger: optional(l.Logger), Attributes: attrs, Resource: l.Resource,
			Source: l.Source, Project: logProject(s.projects[l.ProjectID]),
		})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// levelCountsJSON counts records by level.
type levelCountsJSON map[logs.Level]int64

func levelCounts(c [6]int64) levelCountsJSON {
	out := levelCountsJSON{}
	for i, l := range logs.Levels {
		out[l] = c[i]
	}
	return out
}

type logBucketJSON struct {
	Start  time.Time       `json:"start"`
	Counts levelCountsJSON `json:"counts"`
}

type logVolumeJSON struct {
	BucketSeconds int64           `json:"bucket_seconds"`
	Buckets       []logBucketJSON `json:"buckets"`
	// HasLogs says whether the searched projects ever sent a record, in or out of the window.
	HasLogs bool `json:"has_logs"`
}

// starts lists the buckets of a window, the first holding since.
func starts(since, until time.Time, bucket time.Duration) []time.Time {
	var out []time.Time
	for t := since.Truncate(bucket); t.Before(until); t = t.Add(bucket) {
		out = append(out, t)
	}
	return out
}

// logVolume counts the search's records per level over its time range, every bucket included.
func (a *API) logVolume(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	s, err := a.logSearch(r, m)
	if err != nil {
		return err
	}
	out := logVolumeJSON{Buckets: []logBucketJSON{}}
	if out.HasLogs, err = a.logs.HasLogs(r.Context(), s.filter.ProjectIDs); err != nil {
		return err
	}
	if s.since.IsZero() {
		writeJSON(w, http.StatusOK, out)
		return nil
	}
	bucket := bucketFor(s.until.Sub(s.since), volumeBuckets)
	counts, err := a.logs.LogVolume(r.Context(), s.filter, bucket)
	if err != nil {
		return err
	}
	byStart := map[int64][6]int64{}
	for _, b := range counts {
		byStart[b.Start.UnixNano()] = b.Counts
	}
	out.BucketSeconds = int64(bucket / time.Second)
	for _, t := range starts(s.since, s.until, bucket) {
		out.Buckets = append(out.Buckets, logBucketJSON{Start: t, Counts: levelCounts(byStart[t.UnixNano()])})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

type logPatternJSON struct {
	Pattern  string           `json:"pattern"`
	Count    int64            `json:"count"`
	Level    logs.Level       `json:"level"`
	LastSeen time.Time        `json:"last_seen"`
	Sample   string           `json:"sample"`
	Series   []int64          `json:"series"`
	Project  issueProjectJSON `json:"project"`
}

type logPatternsJSON struct {
	Start         *time.Time       `json:"start"`
	BucketSeconds int64            `json:"bucket_seconds"`
	Patterns      []logPatternJSON `json:"patterns"`
}

// logPatterns groups the search's records by message, most frequent first, each with its trend.
func (a *API) logPatterns(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	s, err := a.logSearch(r, m)
	if err != nil {
		return err
	}
	var (
		bucket time.Duration
		times  []time.Time
	)
	if !s.since.IsZero() {
		bucket = bucketFor(s.until.Sub(s.since), patternBuckets)
		times = starts(s.since, s.until, bucket)
	}
	patterns, err := a.logs.LogPatterns(r.Context(), s.filter, maxLogPatterns, bucket)
	if err != nil {
		return err
	}
	out := logPatternsJSON{BucketSeconds: int64(bucket / time.Second), Patterns: make([]logPatternJSON, 0, len(patterns))}
	if len(times) > 0 {
		out.Start = &times[0]
	}
	for _, p := range patterns {
		series := make([]int64, len(times))
		for _, c := range p.Series {
			if i := slices.IndexFunc(times, func(t time.Time) bool { return t.Equal(c.Start) }); i >= 0 {
				series[i] = c.Count
			}
		}
		out.Patterns = append(out.Patterns, logPatternJSON{
			Pattern: p.Pattern, Count: p.Count, Level: logs.LevelOf(p.MaxSeverity), LastSeen: p.LastSeen,
			Sample: p.Sample, Series: series, Project: logProject(s.projects[p.ProjectID]),
		})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}
