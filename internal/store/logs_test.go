package store_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/logs"
	"github.com/traceletsh/tracelet/internal/store"
)

func (e *issueEnv) log(projectID int64, at time.Time, severity int, body string) store.Log {
	return store.Log{ProjectID: projectID, ReceivedAt: e.clock.now(), Record: logs.Record{
		Time: at, Severity: severity, SeverityText: string(logs.LevelOf(severity)), Body: body,
		Pattern: logs.PatternOf(body), Release: "shop@1.0", Environment: "production", Source: logs.SourceSentry,
	}}
}

func (e *issueEnv) insertLogs(records ...store.Log) {
	e.t.Helper()
	if err := e.s.InsertLogs(e.t.Context(), records); err != nil {
		e.t.Fatal(err)
	}
}

func (e *issueEnv) bodies(f store.LogFilter) []string {
	e.t.Helper()
	page, err := e.s.Logs(e.t.Context(), f)
	if err != nil {
		e.t.Fatal(err)
	}
	out := []string{}
	for _, l := range page.Logs {
		out = append(out, l.Body)
	}
	return out
}

func TestInsertAndListLogs(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	gone, _ := e.s.CreateProject(ctx, e.org.ID, "Gone", "go")
	if err := e.s.DeleteProject(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 30, 9, 0, 0, 123456789, time.UTC)
	full := e.log(e.project.ID, start, 9, "Order 42 placed")
	full.TraceID, full.SpanID, full.Template, full.Pattern = testTrace, spanID(1), "Order {id} placed", "Order {id} placed"
	full.Logger, full.Service = "shop.orders", "api"
	full.Attributes = map[string]any{"order_id": json.Number("42"), "plan": "pro max", "retry": false}
	full.Resource = map[string]any{"telemetry.sdk.language": "python"}

	if err := e.s.InsertLogs(ctx, nil); err != nil {
		t.Fatal(err)
	}
	batch := []store.Log{full, e.log(gone.ID, start, 9, "gone")}
	for i := range 300 {
		batch = append(batch, e.log(e.project.ID, start.Add(-time.Duration(i+1)*time.Second), 5, "bulk"))
	}
	e.insertLogs(batch...)
	e.insertSpans(e.span(e.project.ID, testTrace, 0, 0, "POST /orders", start, time.Millisecond))

	page, err := e.s.Logs(ctx, store.LogFilter{ProjectIDs: []int64{e.project.ID, gone.ID}, Limit: 1})
	if err != nil || len(page.Logs) != 1 || page.NextCursor == "" {
		t.Fatalf("page = %+v, %v", page, err)
	}
	got := page.Logs[0]
	got.ID = 0
	if want := (store.StoredLog{Log: full}); got.Body != want.Body || !got.Time.Equal(start) || got.TraceID != testTrace ||
		got.SpanID != spanID(1) || got.Template != full.Template || got.Logger != "shop.orders" || got.Service != "api" ||
		got.Attributes["plan"] != "pro max" || got.Attributes["retry"] != false || got.Source != logs.SourceSentry ||
		got.Resource["telemetry.sdk.language"] != "python" || !got.HasSpans {
		t.Errorf("stored = %+v", got)
	}

	all := store.LogFilter{ProjectIDs: []int64{e.project.ID}, Limit: 500}
	if n := len(e.bodies(all)); n != 301 {
		t.Errorf("listed %d records", n)
	}
	next := all
	next.Limit, next.Cursor = 200, page.NextCursor
	if n := len(e.bodies(next)); n != 200 {
		t.Errorf("second page has %d records", n)
	}
	next.Cursor = "nope"
	if _, err := e.s.Logs(ctx, next); !errors.Is(err, store.ErrBadCursor) {
		t.Errorf("bad cursor: %v", err)
	}
	oldest := all
	oldest.Oldest, oldest.Limit = true, 1
	if got := e.bodies(oldest); len(got) != 1 || got[0] != "bulk" {
		t.Errorf("oldest = %v", got)
	}
	if page, _ := e.s.Logs(ctx, oldest); page.Logs[0].HasSpans {
		t.Error("a record without a trace has spans")
	}
	if got := e.bodies(store.LogFilter{}); len(got) != 0 {
		t.Errorf("no projects listed %v", got)
	}
}

func TestLogFilters(t *testing.T) {
	e := newIssueEnv(t)
	start := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	tagged := e.log(e.project.ID, start, 17, "Card declined")
	tagged.TraceID, tagged.Logger = testTrace, "payments"
	tagged.Attributes = map[string]any{"order_id": json.Number("42"), "plan": "pro max", "retry": false,
		"note": `"order_id":42,`}
	staging := e.log(e.project.ID, start.Add(time.Minute), 13, "Stock low for A-1")
	staging.Environment, staging.Release = "staging", "shop@2.0"
	staging.Attributes = map[string]any{"order_id": "42", "sku": "A-10", "message.parameter.sku_param": "A-1"}
	e.insertLogs(tagged, staging, e.log(e.project.ID, start.Add(2*time.Minute), 9, "order 7 placed"))

	base := store.LogFilter{ProjectIDs: []int64{e.project.ID}}
	for name, c := range map[string]struct {
		edit func(*store.LogFilter)
		want []string
	}{
		"all":             {func(*store.LogFilter) {}, []string{"order 7 placed", "Stock low for A-1", "Card declined"}},
		"min severity":    {func(f *store.LogFilter) { f.MinSeverity = 13 }, []string{"Stock low for A-1", "Card declined"}},
		"since and until": {func(f *store.LogFilter) { f.Since, f.Until = start.Add(time.Second), start.Add(2*time.Minute) }, []string{"Stock low for A-1"}},
		"environment":     {func(f *store.LogFilter) { f.Environments = []string{"staging"} }, []string{"Stock low for A-1"}},
		"release":         {func(f *store.LogFilter) { f.Releases = []string{"shop@1.0"} }, []string{"order 7 placed", "Card declined"}},
		"trace":           {func(f *store.LogFilter) { f.TraceID = testTrace }, []string{"Card declined"}},
		"pattern":         {func(f *store.LogFilter) { f.Pattern = "order {} placed" }, []string{"order 7 placed"}},
		"words":           {func(f *store.LogFilter) { f.Query = logs.ParseQuery("CARD decl") }, []string{"Card declined"}},
		"like characters": {func(f *store.LogFilter) { f.Query = logs.ParseQuery("100%") }, []string{}},
		"number term":     {func(f *store.LogFilter) { f.Query = logs.ParseQuery("order_id:42") }, []string{"Stock low for A-1", "Card declined"}},
		"string term":     {func(f *store.LogFilter) { f.Query = logs.ParseQuery(`plan:"pro max"`) }, []string{"Card declined"}},
		"term case":       {func(f *store.LogFilter) { f.Query = logs.ParseQuery(`Plan:"Pro Max"`) }, []string{"Card declined"}},
		"bool term":       {func(f *store.LogFilter) { f.Query = logs.ParseQuery("retry:false") }, []string{"Card declined"}},
		"no prefix match": {func(f *store.LogFilter) { f.Query = logs.ParseQuery("sku:A-1") }, []string{}},
		"field term":      {func(f *store.LogFilter) { f.Query = logs.ParseQuery("logger:payments") }, []string{"Card declined"}},
		"trace term":      {func(f *store.LogFilter) { f.Query = logs.ParseQuery("trace:" + testTrace) }, []string{"Card declined"}},
		"level term":      {func(f *store.LogFilter) { f.Query = logs.ParseQuery("level:warning") }, []string{"Stock low for A-1"}},
		"parameter term":  {func(f *store.LogFilter) { f.Query = logs.ParseQuery("sku_param:A-1") }, []string{"Stock low for A-1"}},
		"unknown term":    {func(f *store.LogFilter) { f.Query = logs.ParseQuery("missing:1") }, []string{}},
	} {
		f := base
		c.edit(&f)
		got := e.bodies(f)
		if len(got) != len(c.want) {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: got %v, want %v", name, got, c.want)
				break
			}
		}
	}
}

func TestLogSpanTree(t *testing.T) {
	e := newIssueEnv(t)
	start := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	grandchild := e.span(e.project.ID, testTrace, 2, 0, "render", start, time.Millisecond)
	grandchild.ParentSpanID = spanID(1)
	e.insertSpans(
		e.span(e.project.ID, testTrace, 0, 0, "POST /orders", start, time.Second),
		e.span(e.project.ID, testTrace, 1, 0, "load cart", start, time.Millisecond),
		grandchild,
		e.span(e.project.ID, testTrace, 3, 0, "charge", start, time.Millisecond),
	)
	var batch []store.Log
	for n, body := range []string{"root", "child", "grandchild", "sibling"} {
		l := e.log(e.project.ID, start.Add(time.Duration(n)*time.Second), 9, body)
		l.TraceID, l.SpanID = testTrace, spanID(n)
		batch = append(batch, l)
	}
	e.insertLogs(batch...)

	f := store.LogFilter{ProjectIDs: []int64{e.project.ID}, TraceID: testTrace, Span: spanID(1), Oldest: true}
	if got := e.bodies(f); len(got) != 2 || got[0] != "child" || got[1] != "grandchild" {
		t.Errorf("subtree = %v", got)
	}
	f.Span = spanID(0)
	if got := e.bodies(f); len(got) != 4 {
		t.Errorf("root = %v", got)
	}
}

func TestLogVolumeAndPatterns(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	start := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	var batch []store.Log
	for i := range 5 {
		batch = append(batch, e.log(e.project.ID, start.Add(time.Duration(i)*20*time.Minute), 9, "order 1 placed"))
	}
	batch = append(batch, e.log(e.project.ID, start.Add(10*time.Minute), 17, "card declined"),
		e.log(e.project.ID, start.Add(70*time.Minute), 21, "card declined"))
	e.insertLogs(batch...)
	f := store.LogFilter{ProjectIDs: []int64{e.project.ID}, Since: start}

	volume, err := e.s.LogVolume(ctx, f, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(volume) != 2 || !volume[0].Start.Equal(start) || volume[0].Counts != [6]int64{0, 0, 3, 0, 1, 0} ||
		volume[1].Counts != [6]int64{0, 0, 2, 0, 0, 1} {
		t.Errorf("volume = %+v", volume)
	}

	patterns, err := e.s.LogPatterns(ctx, f, 10, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(patterns) != 2 {
		t.Fatalf("patterns = %+v", patterns)
	}
	if p := patterns[0]; p.Pattern != "order {} placed" || p.Count != 5 || p.MaxSeverity != 9 || p.Sample != "order 1 placed" ||
		len(p.Series) != 2 || p.Series[0].Count != 3 || p.Series[1].Count != 2 || !p.LastSeen.Equal(start.Add(80*time.Minute)) {
		t.Errorf("first pattern = %+v", p)
	}
	if p := patterns[1]; p.Pattern != "card declined" || p.Count != 2 || p.MaxSeverity != 21 || len(p.Series) != 2 {
		t.Errorf("second pattern = %+v", p)
	}
	if top, _ := e.s.LogPatterns(ctx, f, 1, 0); len(top) != 1 || top[0].Series != nil {
		t.Errorf("top pattern without series = %+v", top)
	}
}

func TestLogRetention(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	other, err := e.s.CreateOrganization(ctx, "Other", e.owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	theirs, _ := e.s.CreateProject(ctx, other.ID, "Theirs", "go")
	days := 3
	other.LogRetentionDays = &days
	if err := e.s.UpdateOrganization(ctx, other); err != nil {
		t.Fatal(err)
	}
	start := e.clock.now()
	e.insertLogs(e.log(e.project.ID, start, 9, "old"), e.log(theirs.ID, start, 9, "old"))
	e.clock.advance(5 * 24 * time.Hour)
	e.insertLogs(e.log(e.project.ID, start, 9, "new"))

	// Five days on, the other organization keeps three days, its own setting, and this one the
	// server's default of ten.
	if n, err := e.s.ApplyLogRetention(ctx, 10); err != nil || n != 1 {
		t.Fatalf("deleted %d: %v", n, err)
	}
	e.clock.advance(6 * 24 * time.Hour)
	if n, err := e.s.ApplyLogRetention(ctx, 10); err != nil || n != 1 {
		t.Fatalf("deleted %d: %v", n, err)
	}
	if got := e.bodies(store.LogFilter{ProjectIDs: []int64{e.project.ID, theirs.ID}}); len(got) != 1 || got[0] != "new" {
		t.Errorf("left = %v", got)
	}
}
