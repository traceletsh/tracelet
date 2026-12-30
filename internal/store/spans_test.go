package store_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/span"
	"github.com/traceletsh/tracelet/internal/store"
)

const testTrace = "3c4c70b720d74131bda3bebf9a5a3cd2"

func spanID(n int) string { return fmt.Sprintf("%016x", n+1) }

func (e *issueEnv) span(projectID int64, trace string, n, segment int, name string, start time.Time, d time.Duration) store.Span {
	s := store.Span{ProjectID: projectID, ReceivedAt: e.clock.now(), Span: span.Span{
		TraceID: trace, SpanID: spanID(n), SegmentID: spanID(segment), IsSegment: n == segment, Name: name,
		Kind: span.KindInternal, Op: "db", Status: span.StatusOK, Start: start, Duration: d,
		Release: "shop@1.0", Environment: "production", Source: span.SourceSentry,
	}}
	if n != segment {
		s.ParentSpanID = spanID(segment)
	}
	return s
}

func (e *issueEnv) insertSpans(spans ...store.Span) {
	e.t.Helper()
	if err := e.s.InsertSpans(e.t.Context(), spans); err != nil {
		e.t.Fatal(err)
	}
}

func TestInsertSpans(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	gone, _ := e.s.CreateProject(ctx, e.org.ID, "Gone", "go")
	if err := e.s.DeleteProject(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 18, 11, 0, 0, 123456789, time.UTC)
	root := e.span(e.project.ID, testTrace, 0, 0, "POST /orders", start, 250*time.Millisecond)
	root.Kind, root.Op, root.Status, root.StatusMessage = span.KindServer, "http.server", span.StatusError, "not_found"
	root.Service = "api"
	root.Attributes = map[string]any{"http.response.status_code": 404, "customer.plan": "pro"}
	root.Resource = map[string]any{"sentry.sdk.name": "sentry.go"}
	root.Events = []span.Event{{Name: "exception", Time: start, Attributes: map[string]any{"exception.type": "Error"}}}
	root.Links = []span.Link{{TraceID: "99276425506fdfa827a16df1920a9e6e", SpanID: "ade93de1ef633e49"}}
	child := e.span(e.project.ID, testTrace, 1, 0, "SELECT 1", start.Add(time.Millisecond), time.Millisecond)

	if err := e.s.InsertSpans(ctx, nil); err != nil {
		t.Fatal(err)
	}
	// More spans than one INSERT holds, a span of a deleted project, and a span sent twice.
	batch := []store.Span{root, child, child, e.span(gone.ID, testTrace, 2, 2, "gone", start, 0)}
	for i := range 450 {
		batch = append(batch, e.span(e.project.ID, "99276425506fdfa827a16df1920a9e6e", i, 0, "bulk", start, 0))
	}
	e.insertSpans(batch...)
	e.insertSpans(root)

	got, err := e.s.TraceSpans(ctx, []int64{e.project.ID, gone.ID}, testTrace, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("trace has %d spans, want 2: %+v", len(got), got)
	}
	r, c := got[0], got[1]
	if r.ID == 0 || r.SpanID != spanID(0) || !r.IsSegment || r.SegmentID != r.SpanID || r.ParentSpanID != "" ||
		r.Name != "POST /orders" || r.Kind != span.KindServer || r.Op != "http.server" || r.Status != span.StatusError ||
		r.StatusMessage != "not_found" || !r.Start.Equal(start) || r.Duration != 250*time.Millisecond || r.Service != "api" ||
		r.Release != "shop@1.0" || r.Environment != "production" || r.Source != span.SourceSentry || !r.ReceivedAt.Equal(e.clock.now()) {
		t.Errorf("root = %+v", r)
	}
	if r.Attributes["http.response.status_code"] != float64(404) || r.Resource["sentry.sdk.name"] != "sentry.go" ||
		len(r.Events) != 1 || !r.Events[0].Time.Equal(start) || len(r.Links) != 1 || r.Links[0].SpanID != "ade93de1ef633e49" {
		t.Errorf("root details = %v %v %+v %+v", r.Attributes, r.Resource, r.Events, r.Links)
	}
	if c.ParentSpanID != r.SpanID || c.IsSegment || c.Attributes == nil || c.Events != nil || c.Links != nil || c.Resource != nil {
		t.Errorf("child = %+v", c)
	}
	if limited, _ := e.s.TraceSpans(ctx, []int64{e.project.ID}, "99276425506fdfa827a16df1920a9e6e", 10); len(limited) != 10 {
		t.Errorf("limited to %d spans", len(limited))
	}
	if none, _ := e.s.TraceSpans(ctx, nil, testTrace, 10); none != nil {
		t.Errorf("no projects, spans %+v", none)
	}
}

func TestFillSegments(t *testing.T) {
	e := newIssueEnv(t)
	start := time.Date(2026, 12, 18, 11, 0, 0, 0, time.UTC)
	otlp := func(n, parent int, segment bool) store.Span {
		s := e.span(e.project.ID, testTrace, n, n, "span", start, time.Millisecond)
		s.Source, s.IsSegment, s.SegmentID, s.ParentSpanID = span.SourceOTLP, segment, "", spanID(parent)
		if segment {
			s.SegmentID = s.SpanID
		}
		return s
	}
	// A service's spans in the order its exporter sends them: the deepest end, and come, first.
	e.insertSpans(otlp(3, 2, false))
	e.insertSpans(otlp(2, 1, false), otlp(4, 1, false))
	e.insertSpans(otlp(1, 0, true))
	got, err := e.s.TraceSpans(t.Context(), []int64{e.project.ID}, testTrace, 10)
	if err != nil || len(got) != 4 {
		t.Fatalf("spans = %+v, %v", got, err)
	}
	for _, s := range got {
		if s.SegmentID != spanID(1) {
			t.Errorf("span %s has segment %q", s.SpanID, s.SegmentID)
		}
	}
}

func TestTraceSegments(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	api, _ := e.s.CreateProject(ctx, e.org.ID, "API", "node")
	now := e.clock.now()
	traces := []string{"00000000000000000000000000000001", "00000000000000000000000000000002", "00000000000000000000000000000003"}

	// Shop has three requests, an hour apart; the slowest failed. API served the middle one.
	checkout := e.span(e.project.ID, traces[0], 0, 0, "POST /checkout", now.Add(-3*time.Hour), 900*time.Millisecond)
	checkout.Status = span.StatusError
	cart := e.span(e.project.ID, traces[1], 0, 0, "GET /cart_100%", now.Add(-2*time.Hour), 100*time.Millisecond)
	cart.Environment = "staging"
	home := e.span(e.project.ID, traces[2], 0, 0, "GET /", now.Add(-time.Hour), 300*time.Millisecond)
	home.Release = "shop@2.0"
	price := e.span(api.ID, traces[1], 5, 5, "GET /price", now.Add(-2*time.Hour+time.Millisecond), 50*time.Millisecond)
	e.insertSpans(checkout, cart, home, price,
		e.span(e.project.ID, traces[0], 1, 0, "SELECT", checkout.Start, time.Millisecond),
		e.span(e.project.ID, traces[0], 2, 0, "SELECT", checkout.Start, time.Millisecond),
		e.span(api.ID, traces[1], 6, 5, "SELECT", price.Start, time.Millisecond))

	// Two errors in the checkout, one in its query; one in API's part of the second trace.
	claimed := e.enqueue(e.project.ID, "e1", "e2")
	first, second := e.event(claimed[0], "h1", now), e.event(claimed[1], "h2", now)
	first.TraceID, first.SpanID = traces[0], spanID(0)
	second.TraceID, second.SpanID = traces[0], spanID(2)
	e.save(first, second)
	inAPI := e.event(e.enqueue(api.ID, "e3")[0], "h3", now)
	inAPI.TraceID, inAPI.SpanID = traces[1], spanID(6)
	e.save(inAPI)

	list := func(f store.TraceFilter) []string {
		t.Helper()
		if f.ProjectIDs == nil {
			f.ProjectIDs = []int64{e.project.ID, api.ID}
		}
		page, err := e.s.TraceSegments(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, s := range page.Segments {
			names = append(names, fmt.Sprintf("%s %d/%d", s.Name, s.Spans, s.Errors))
		}
		return names
	}
	check := func(name string, got []string, want ...string) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	check("newest first", list(store.TraceFilter{}), "GET / 1/0", "GET /price 2/1", "GET /cart_100% 1/0", "POST /checkout 3/2")
	check("longest first", list(store.TraceFilter{Sort: store.SortTraceDuration}), "POST /checkout 3/2", "GET / 1/0", "GET /cart_100% 1/0", "GET /price 2/1")
	check("project", list(store.TraceFilter{ProjectIDs: []int64{api.ID}}), "GET /price 2/1")
	check("since", list(store.TraceFilter{Since: now.Add(-90 * time.Minute)}), "GET / 1/0")
	check("min duration", list(store.TraceFilter{MinDuration: 300 * time.Millisecond}), "GET / 1/0", "POST /checkout 3/2")
	check("status", list(store.TraceFilter{Status: span.StatusError}), "POST /checkout 3/2")
	check("environment", list(store.TraceFilter{Environments: []string{"staging"}}), "GET /cart_100% 1/0")
	check("release", list(store.TraceFilter{Releases: []string{"shop@2.0"}}), "GET / 1/0")
	check("query", list(store.TraceFilter{Query: " CART_100% "}), "GET /cart_100% 1/0")
	check("query wildcards are literal", list(store.TraceFilter{Query: "%"}), "GET /cart_100% 1/0")
	if got, _ := e.s.TraceSegments(ctx, store.TraceFilter{}); got.Segments != nil {
		t.Errorf("no projects: %+v", got)
	}

	for _, sort := range []store.TraceSort{store.SortTraceStart, store.SortTraceDuration} {
		var names []string
		f := store.TraceFilter{ProjectIDs: []int64{e.project.ID, api.ID}, Sort: sort, Limit: 3}
		for {
			page, err := e.s.TraceSegments(ctx, f)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range page.Segments {
				names = append(names, s.Name)
			}
			if page.NextCursor == "" {
				break
			}
			f.Cursor = page.NextCursor
		}
		if len(names) != 4 {
			t.Errorf("paging by %s: %q", sort, names)
		}
	}
	for _, bad := range []string{"x", "1", "a:1", "1:b"} {
		if _, err := e.s.TraceSegments(ctx, store.TraceFilter{ProjectIDs: []int64{api.ID}, Cursor: bad}); !errors.Is(err, store.ErrBadCursor) {
			t.Errorf("cursor %q: %v", bad, err)
		}
	}

	errs, err := e.s.TraceErrors(ctx, []int64{e.project.ID, api.ID}, traces[0], 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != 2 || errs[0].SpanID != spanID(0) || errs[0].IssueNumber != 1 || errs[0].Title != "Error e1" ||
		errs[0].Level != "error" || errs[0].ProjectID != e.project.ID || errs[0].IssueID == 0 || errs[0].EventID != "e1" {
		t.Errorf("errors = %+v", errs)
	}
	if other, _ := e.s.TraceErrors(ctx, []int64{api.ID}, traces[0], 10); len(other) != 0 {
		t.Errorf("errors of other projects: %+v", other)
	}
}

func TestTraceRetention(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	other, err := e.s.CreateOrganization(ctx, "Other", e.owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	theirs, _ := e.s.CreateProject(ctx, other.ID, "Theirs", "go")
	if _, err := e.d.Write.ExecContext(ctx, e.d.Rebind(`UPDATE organizations SET trace_retention_days = 3 WHERE id = ?`), other.ID); err != nil {
		t.Fatal(err)
	}
	start := e.clock.now()
	e.insertSpans(e.span(e.project.ID, testTrace, 0, 0, "old", start, 0), e.span(theirs.ID, testTrace, 1, 1, "old", start, 0))
	e.clock.advance(5 * 24 * time.Hour)
	e.insertSpans(e.span(e.project.ID, testTrace, 2, 2, "new", start, 0))

	// Five days on, the other organization keeps three days and this one the default of ten.
	n, err := e.s.ApplyTraceRetention(ctx, 10)
	if err != nil || n != 1 {
		t.Fatalf("deleted %d: %v", n, err)
	}
	e.clock.advance(6 * 24 * time.Hour)
	if n, err := e.s.ApplyTraceRetention(ctx, 10); err != nil || n != 1 {
		t.Fatalf("deleted %d: %v", n, err)
	}
	left, _ := e.s.TraceSpans(ctx, []int64{e.project.ID, theirs.ID}, testTrace, 10)
	if len(left) != 1 || left[0].Name != "new" {
		t.Errorf("left = %+v", left)
	}
}
