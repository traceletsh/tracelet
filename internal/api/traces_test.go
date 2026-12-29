package api

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/span"
	"github.com/traceletsh/tracelet/internal/store"
)

const apiTrace = "3c4c70b720d74131bda3bebf9a5a3cd2"

func traceSpan(projectID int64, n, segment int, name string, start time.Time, d time.Duration) store.Span {
	s := store.Span{ProjectID: projectID, ReceivedAt: start, Span: span.Span{
		TraceID: apiTrace, SpanID: fmt.Sprintf("%016x", n+1), SegmentID: fmt.Sprintf("%016x", segment+1),
		IsSegment: n == segment, Name: name, Kind: span.KindServer, Op: "http.server", Status: span.StatusOK,
		Start: start, Duration: d, Release: "web@1.0", Environment: "production", Source: span.SourceSentry,
		Attributes: map[string]any{"http.route": name},
	}}
	if n != segment {
		s.ParentSpanID, s.Kind, s.Op = s.SegmentID, span.KindClient, "db"
	}
	return s
}

// saveTraceEvent stores an error that happened in span n of the test trace.
func (e *env) saveTraceEvent(projectID int64, eventID string, n int, at time.Time) {
	e.t.Helper()
	ctx := e.t.Context()
	if err := e.store.EnqueueEvents(ctx, []store.QueuedEvent{{ProjectID: projectID, Kind: store.KindSentryEvent, EventID: eventID, Payload: []byte("{}"), ReceivedAt: at}}); err != nil {
		e.t.Fatal(err)
	}
	claimed, err := e.store.ClaimEvents(ctx, store.KindSentryEvent, "test", 10, time.Minute)
	if err != nil || len(claimed) != 1 {
		e.t.Fatalf("claimed %d: %v", len(claimed), err)
	}
	payload, _ := event.Encode(&event.Event{EventID: eventID, ProjectID: projectID, Timestamp: at, Received: at, Level: event.LevelError, Platform: "node"})
	_, err = e.store.SaveEvents(ctx, []store.NewEvent{{
		QueueID: claimed[0].ID, ProjectID: projectID, EventID: eventID, Hash: "h-" + eventID, GroupingVersion: 1,
		Type: "error", Title: "Error: card declined", Culprit: "checkout", Metadata: `{"type":"Error"}`, Level: "error",
		Platform: "node", Timestamp: at, ReceivedAt: at, TraceID: apiTrace, SpanID: fmt.Sprintf("%016x", n+1), Payload: payload,
	}})
	if err != nil {
		e.t.Fatal(err)
	}
}

func TestTraces(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	var web, apiProject, foreign projectJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", createProjectRequest{Name: "Web", Platform: "javascript"}).decode(t, &web)
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", createProjectRequest{Name: "API", Platform: "node"}).decode(t, &apiProject)
	var other organizationJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations", organizationRequest{Name: "Second"}).decode(t, &other)
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/"+other.Slug+"/projects", createProjectRequest{Name: "Elsewhere", Platform: "go"}).decode(t, &foreign)

	now := e.clock()
	start := now.Add(-time.Hour)
	failed := traceSpan(apiProject.ID, 2, 2, "POST /checkout", start.Add(10*time.Millisecond), 80*time.Millisecond)
	failed.Status, failed.StatusMessage = span.StatusError, "internal_error"
	old := traceSpan(web.ID, 4, 4, "/old", now.Add(-3*24*time.Hour), 10*time.Millisecond)
	old.TraceID = "99276425506fdfa827a16df1920a9e6e"
	spans := []store.Span{
		traceSpan(web.ID, 0, 0, "/checkout", start, 400*time.Millisecond),
		traceSpan(web.ID, 1, 0, "fetch", start.Add(5*time.Millisecond), 100*time.Millisecond),
		failed,
		traceSpan(apiProject.ID, 3, 2, "SELECT", start.Add(20*time.Millisecond), 1500*time.Microsecond),
		traceSpan(foreign.ID, 9, 9, "secret", start, time.Second),
		old,
	}
	if err := e.store.InsertSpans(t.Context(), spans); err != nil {
		t.Fatal(err)
	}
	e.saveTraceEvent(apiProject.ID, "e1", 3, start.Add(21*time.Millisecond))

	var page struct {
		Traces []struct {
			TraceID       string           `json:"trace_id"`
			Name          string           `json:"name"`
			Status        string           `json:"status"`
			StatusMessage *string          `json:"status_message"`
			DurationMS    float64          `json:"duration_ms"`
			Spans         int64            `json:"spans"`
			Errors        int64            `json:"errors"`
			Release       *string          `json:"release"`
			Project       issueProjectJSON `json:"project"`
		} `json:"traces"`
		NextCursor *string `json:"next_cursor"`
	}
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/traces", nil).decode(t, &page)
	if len(page.Traces) != 2 || page.NextCursor != nil {
		t.Fatalf("traces = %+v", page)
	}
	checkout, home := page.Traces[0], page.Traces[1]
	if checkout.Name != "POST /checkout" || checkout.Project.Slug != apiProject.Slug || checkout.Status != "error" ||
		checkout.StatusMessage == nil || *checkout.StatusMessage != "internal_error" || checkout.DurationMS != 80 ||
		checkout.Spans != 2 || checkout.Errors != 1 || checkout.TraceID != apiTrace || checkout.Release == nil {
		t.Errorf("checkout = %+v", checkout)
	}
	if home.Name != "/checkout" || home.Project.Slug != web.Slug || home.Spans != 2 || home.Errors != 0 || home.DurationMS != 400 {
		t.Errorf("home = %+v", home)
	}
	names := func(query string) []string {
		t.Helper()
		owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/traces?"+query, nil).decode(t, &page)
		var out []string
		for _, tr := range page.Traces {
			out = append(out, tr.Name)
		}
		return out
	}
	for query, want := range map[string]string{
		"period=7d":                   "[POST /checkout /checkout /old]",
		"period=7d&sort=duration":     "[/checkout POST /checkout /old]",
		"project=" + web.Slug:         "[/checkout]",
		"status=error":                "[POST /checkout]",
		"min_duration_ms=100":         "[/checkout]",
		"query=post":                  "[POST /checkout]",
		"environment=staging":         "[]",
		"release=web%401.0&period=7d": "[POST /checkout /checkout /old]",
	} {
		if got := fmt.Sprint(names(query)); got != want {
			t.Errorf("%s: %s, want %s", query, got, want)
		}
	}
	for _, bad := range []string{"sort=name", "status=unset", "period=1y", "min_duration_ms=-1", "min_duration_ms=x", "project=nope", "cursor=x"} {
		if r := owner.do("GET", "/api/v1/organizations/default/traces?"+bad, nil); r.status != http.StatusBadRequest {
			t.Errorf("%s: status %d", bad, r.status)
		}
	}

	var trace struct {
		TraceID   string `json:"trace_id"`
		Truncated bool   `json:"truncated"`
		Spans     []struct {
			SpanID       string         `json:"span_id"`
			ParentSpanID *string        `json:"parent_span_id"`
			ProjectID    int64          `json:"project_id"`
			Name         string         `json:"name"`
			Kind         string         `json:"kind"`
			DurationMS   float64        `json:"duration_ms"`
			Attributes   map[string]any `json:"attributes"`
		} `json:"spans"`
		Errors []struct {
			EventID string  `json:"event_id"`
			ShortID string  `json:"short_id"`
			SpanID  *string `json:"span_id"`
			IssueID int64   `json:"issue_id"`
		} `json:"errors"`
		Projects []issueProjectJSON `json:"projects"`
	}
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/traces/"+apiTrace, nil).decode(t, &trace)
	if trace.TraceID != apiTrace || trace.Truncated || len(trace.Spans) != 4 || len(trace.Projects) != 2 {
		t.Fatalf("trace = %+v", trace)
	}
	for _, s := range trace.Spans {
		if s.ProjectID == foreign.ID {
			t.Errorf("trace shows another organization's span %+v", s)
		}
	}
	if s := trace.Spans[3]; s.Name != "SELECT" || s.DurationMS != 1.5 || s.ParentSpanID == nil || s.Kind != "client" || s.Attributes["http.route"] != "SELECT" {
		t.Errorf("query span = %+v", s)
	}
	if len(trace.Errors) != 1 || trace.Errors[0].EventID != "e1" || trace.Errors[0].ShortID != "API-1" ||
		trace.Errors[0].SpanID == nil || *trace.Errors[0].SpanID != fmt.Sprintf("%016x", 4) {
		t.Errorf("errors = %+v", trace.Errors)
	}
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/traces/3C4C70B7-20D7-4131-BDA3-BEBF9A5A3CD2", nil)
	owner.expect(http.StatusNotFound, "GET", "/api/v1/organizations/default/traces/00000000000000000000000000000abc", nil)
	owner.expect(http.StatusNotFound, "GET", "/api/v1/organizations/default/traces/nope", nil)
	var elsewhere struct {
		Spans []struct {
			Name string `json:"name"`
		} `json:"spans"`
	}
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/"+other.Slug+"/traces/"+apiTrace, nil).decode(t, &elsewhere)
	if len(elsewhere.Spans) != 1 || elsewhere.Spans[0].Name != "secret" {
		t.Errorf("other organization's trace = %+v", elsewhere)
	}
	e.client().expect(http.StatusUnauthorized, "GET", "/api/v1/organizations/default/traces", nil)
}
