package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/span"
	"github.com/traceletsh/tracelet/internal/store"
)

const (
	tracePageSize = 50
	// maxTraceSpans bounds the spans served of one trace, enough for a page to draw.
	maxTraceSpans  = 10000
	maxTraceErrors = 100
	// maxTraceDuration bounds the minimum duration filter, at a day in milliseconds.
	maxTraceDuration = 24 * 60 * 60 * 1000
)

// tracePeriods are the time ranges a list of traces can cover, in hours.
var tracePeriods = map[string]int{"1h": 1, "24h": 24, "7d": 7 * 24, "14d": 14 * 24, "30d": 30 * 24}

type traceRowJSON struct {
	TraceID       string           `json:"trace_id"`
	SpanID        string           `json:"span_id"`
	Name          string           `json:"name"`
	Op            *string          `json:"op"`
	Status        span.Status      `json:"status"`
	StatusMessage *string          `json:"status_message"`
	Start         time.Time        `json:"start"`
	DurationMS    float64          `json:"duration_ms"`
	Release       *string          `json:"release"`
	Environment   *string          `json:"environment"`
	Spans         int64            `json:"spans"`
	Errors        int64            `json:"errors"`
	Project       issueProjectJSON `json:"project"`
}

type tracePageJSON struct {
	Traces     []traceRowJSON `json:"traces"`
	NextCursor *string        `json:"next_cursor"`
}

// listTraces serves one row per segment, such as a Sentry transaction, rather than per trace:
// a trace across several services has a row for each.
func (a *API) listTraces(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	params := r.URL.Query()
	f := fieldErrors{}
	filter := store.TraceFilter{
		Query:  strings.TrimSpace(params.Get("query")),
		Sort:   store.TraceSort(params.Get("sort")),
		Cursor: params.Get("cursor"),
		Limit:  tracePageSize,
	}
	if filter.Sort == "" {
		filter.Sort = store.SortTraceStart
	} else if !filter.Sort.Valid() {
		f["sort"] = "Must be start or duration."
	}
	switch status := span.Status(params.Get("status")); status {
	case "", span.StatusOK, span.StatusError:
		filter.Status = status
	default:
		f["status"] = "Must be ok or error."
	}
	period := params.Get("period")
	if period == "" {
		period = "24h"
	}
	if hours, ok := tracePeriods[period]; ok {
		filter.Since = a.now().Add(-time.Duration(hours) * time.Hour)
	} else {
		f["period"] = "Must be 1h, 24h, 7d, 14d or 30d."
	}
	if v := params.Get("min_duration_ms"); v != "" {
		ms, err := strconv.Atoi(v)
		if err != nil || ms < 0 || ms > maxTraceDuration {
			f["min_duration_ms"] = "Must be a number of milliseconds up to a day."
		}
		filter.MinDuration = time.Duration(ms) * time.Millisecond
	}
	if len([]rune(filter.Query)) > maxQueryLength {
		f["query"] = "Must be at most " + strconv.Itoa(maxQueryLength) + " characters."
	}
	filter.Environments = scopeValues(params["environment"], "environment", f)
	filter.Releases = scopeValues(params["release"], "release", f)
	projects, ids, err := a.projectsNamed(r, m, params["project"], f)
	if err != nil {
		return err
	}
	if err := f.err(); err != nil {
		return err
	}
	byID := map[int64]store.Project{}
	for _, p := range projects {
		byID[p.ID] = p
		if len(params["project"]) == 0 {
			ids = append(ids, p.ID)
		}
	}
	filter.ProjectIDs = ids

	page, err := a.traces.TraceSegments(r.Context(), filter)
	if errors.Is(err, store.ErrBadCursor) {
		return invalid(fieldErrors{"cursor": "This page no longer exists; start from the first page."})
	}
	if err != nil {
		return err
	}
	out := tracePageJSON{Traces: make([]traceRowJSON, 0, len(page.Segments)), NextCursor: optional(page.NextCursor)}
	for _, s := range page.Segments {
		p := byID[s.ProjectID]
		out.Traces = append(out.Traces, traceRowJSON{
			TraceID: s.TraceID, SpanID: s.SpanID, Name: s.Name, Op: optional(s.Op), Status: s.Status,
			StatusMessage: optional(s.StatusMessage), Start: s.Start, DurationMS: milliseconds(s.Duration),
			Release: optional(s.Release), Environment: optional(s.Environment), Spans: s.Spans, Errors: s.Errors,
			Project: issueProjectJSON{ID: p.ID, Slug: p.Slug, Name: p.Name, Platform: p.Platform},
		})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

type spanJSON struct {
	SpanID        string         `json:"span_id"`
	ParentSpanID  *string        `json:"parent_span_id"`
	SegmentID     *string        `json:"segment_id"`
	IsSegment     bool           `json:"is_segment"`
	ProjectID     int64          `json:"project_id"`
	Name          string         `json:"name"`
	Kind          span.Kind      `json:"kind"`
	Op            *string        `json:"op"`
	Status        span.Status    `json:"status"`
	StatusMessage *string        `json:"status_message"`
	Start         time.Time      `json:"start"`
	DurationMS    float64        `json:"duration_ms"`
	Service       *string        `json:"service"`
	Release       *string        `json:"release"`
	Environment   *string        `json:"environment"`
	Attributes    map[string]any `json:"attributes"`
	Events        []span.Event   `json:"events"`
	Links         []span.Link    `json:"links"`
	Resource      map[string]any `json:"resource"`
	Source        span.Source    `json:"source"`
}

type traceErrorJSON struct {
	EventID   string    `json:"event_id"`
	IssueID   int64     `json:"issue_id"`
	ShortID   string    `json:"short_id"`
	ProjectID int64     `json:"project_id"`
	SpanID    *string   `json:"span_id"`
	Title     string    `json:"title"`
	Level     string    `json:"level"`
	Timestamp time.Time `json:"timestamp"`
}

type traceJSON struct {
	TraceID string `json:"trace_id"`
	// Truncated says the trace has more spans than were served; the latest are left out.
	Truncated bool               `json:"truncated"`
	Spans     []spanJSON         `json:"spans"`
	Errors    []traceErrorJSON   `json:"errors"`
	Projects  []issueProjectJSON `json:"projects"`
}

// getTrace serves a trace's spans and errors in every project of the organization: one trace
// can cross a frontend and the services behind it. A trace with neither is not found.
func (a *API) getTrace(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	traceID, ok := span.TraceID(r.PathValue("trace"))
	if !ok {
		return store.ErrNotFound
	}
	projects, err := a.store.Projects(r.Context(), m.ID)
	if err != nil {
		return err
	}
	byID := map[int64]store.Project{}
	ids := make([]int64, 0, len(projects))
	for _, p := range projects {
		byID[p.ID] = p
		ids = append(ids, p.ID)
	}
	spans, err := a.traces.TraceSpans(r.Context(), ids, traceID, maxTraceSpans+1)
	if err != nil {
		return err
	}
	errs, err := a.store.TraceErrors(r.Context(), ids, traceID, maxTraceErrors)
	if err != nil {
		return err
	}
	if len(spans) == 0 && len(errs) == 0 {
		return store.ErrNotFound
	}
	out := traceJSON{
		TraceID: traceID, Truncated: len(spans) > maxTraceSpans,
		Spans: make([]spanJSON, 0, len(spans)), Errors: make([]traceErrorJSON, 0, len(errs)),
		Projects: []issueProjectJSON{},
	}
	spans = spans[:min(len(spans), maxTraceSpans)]
	seen := map[int64]bool{}
	project := func(id int64) {
		if p, ok := byID[id]; ok && !seen[id] {
			seen[id] = true
			out.Projects = append(out.Projects, issueProjectJSON{ID: p.ID, Slug: p.Slug, Name: p.Name, Platform: p.Platform})
		}
	}
	for _, s := range spans {
		project(s.ProjectID)
		attrs := s.Attributes
		if attrs == nil {
			attrs = map[string]any{}
		}
		out.Spans = append(out.Spans, spanJSON{
			SpanID: s.SpanID, ParentSpanID: optional(s.ParentSpanID), SegmentID: optional(s.SegmentID),
			IsSegment: s.IsSegment, ProjectID: s.ProjectID, Name: s.Name, Kind: s.Kind, Op: optional(s.Op),
			Status: s.Status, StatusMessage: optional(s.StatusMessage), Start: s.Start,
			DurationMS: milliseconds(s.Duration), Service: optional(s.Service), Release: optional(s.Release),
			Environment: optional(s.Environment), Attributes: attrs, Events: s.Events, Links: s.Links,
			Resource: s.Resource, Source: s.Source,
		})
	}
	for _, e := range errs {
		project(e.ProjectID)
		p := byID[e.ProjectID]
		out.Errors = append(out.Errors, traceErrorJSON{
			EventID: e.EventID, IssueID: e.IssueID, ShortID: strings.ToUpper(p.Slug) + "-" + strconv.FormatInt(e.IssueNumber, 10),
			ProjectID: e.ProjectID, SpanID: optional(e.SpanID), Title: e.Title, Level: e.Level, Timestamp: e.Timestamp,
		})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func milliseconds(d time.Duration) float64 {
	return float64(d.Microseconds()) / 1000
}
