package otlp

import (
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/golden"
	"github.com/traceletsh/tracelet/internal/grouping"
	"github.com/traceletsh/tracelet/internal/span"
)

// The fixtures are exports that OpenTelemetry SDKs sent, as OTLP JSON, with machine details
// taken out: Python 1.46 with Flask, Node.js (sdk-node 0.303, OTLP/HTTP JSON), Go 1.48 with
// otelhttp, and the Java agent 2.34.
func fixture(t *testing.T, name string) *tracepb.TracesData {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	data := &tracepb.TracesData{}
	if err := decode(b, encodingJSON, data); err != nil {
		t.Fatal(err)
	}
	return data
}

func spanNamed(t *testing.T, x *export, name string) span.Span {
	t.Helper()
	for _, s := range x.spans {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no span %q", name)
	return span.Span{}
}

func titles(events []*event.Event) []string {
	var out []string
	for _, e := range events {
		out = append(out, grouping.Group(e).Title)
	}
	slices.Sort(out)
	return out
}

// A changed hash splits existing issues on upgrade, even with the same titles.
func TestFixtureGrouping(t *testing.T) {
	var lines []string
	for _, name := range []string{"go", "java", "node", "python"} {
		x := readExport(fixture(t, name).GetResourceSpans(), 100)
		x.mergeFailures()
		for _, e := range x.errorEvents() {
			g := grouping.Group(e)
			lines = append(lines, name+" | "+g.Hash+" | "+g.Title+" | "+g.Culprit)
		}
	}
	slices.Sort(lines)
	golden.Check(t, "testdata/grouping.golden", strings.Join(lines, "\n")+"\n")
}

func TestProtobufAndJSONAgree(t *testing.T) {
	data := fixture(t, "python")
	b, err := proto.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	got := &tracepb.TracesData{}
	if err := decode(b, encodingProtobuf, got); err != nil || !proto.Equal(got, data) {
		t.Fatalf("protobuf = %v, %v", got, err)
	}
	if id := data.GetResourceSpans()[0].GetScopeSpans()[0].GetSpans()[0].GetTraceId(); len(id) != 16 {
		t.Errorf("trace ID read as %x", id)
	}
	for _, bad := range []string{`{`, `{"resourceSpans": 3}`} {
		if err := decode([]byte(bad), encodingJSON, &tracepb.TracesData{}); err == nil {
			t.Errorf("%s: read", bad)
		}
	}
}

func TestPythonExport(t *testing.T) {
	x := readExport(fixture(t, "python").GetResourceSpans(), 100)
	if len(x.spans) != 5 || x.rejected != 0 {
		t.Fatalf("spans = %d, rejected %d", len(x.spans), x.rejected)
	}
	server := spanNamed(t, x, "GET /checkout/<int:order_id>")
	if !server.IsSegment || server.SegmentID != server.SpanID || server.Kind != span.KindServer || server.Op != "http.server" ||
		server.Status != span.StatusError || server.StatusMessage != "RuntimeError: checkout failed" ||
		server.Service != "shop" || server.Release != "2.0.0" || server.Environment != "production" || server.Source != span.SourceOTLP ||
		server.Attributes["http.route"] != "/checkout/<int:order_id>" || server.Attributes["otel.scope.name"] != "opentelemetry.instrumentation.flask" ||
		server.Resource["telemetry.sdk.language"] != "python" || server.Resource["service.name"] != nil || len(server.Events) != 1 {
		t.Errorf("server = %+v", server)
	}
	if charge := spanNamed(t, x, "charge card"); charge.IsSegment || charge.SegmentID != server.SpanID || charge.Resource != nil ||
		charge.Kind != span.KindClient || charge.Attributes["order.id"] != int64(1007) {
		t.Errorf("child = %+v", charge)
	}
	x.mergeFailures()
	events := x.errorEvents()
	if got := titles(events); !slices.Equal(got, []string{"KeyError: 'sku'", "ValueError: card declined for order 1007"}) {
		t.Fatalf("titles = %v", got)
	}
	e := events[0]
	if e.SpanID != server.SpanID || e.TraceID != server.TraceID || len(e.Exceptions) != 2 || !e.RootCause ||
		e.Platform != "python" || e.Release != "2.0.0" || e.Environment != "production" || e.Tags["service"] != "shop" ||
		e.Transaction != server.Name || e.Request == nil || e.Request.Method != http.MethodGet || e.Request.URL != "http://localhost/checkout/1007" ||
		e.SDK == nil || e.SDK.Name != "opentelemetry.python" || e.Source != event.SourceOTLP || e.Level != event.LevelError || len(e.EventID) != 32 {
		t.Errorf("event = %+v", e)
	}
	if culprit := grouping.Group(e).Culprit; culprit != "shop/app.py in charge" {
		t.Errorf("culprit = %q", culprit)
	}
	if handled := events[1]; handled.Extra["retry"] != true {
		t.Errorf("handled exception's own attributes = %+v", handled.Extra)
	}
}

func TestNodeExport(t *testing.T) {
	x := readExport(fixture(t, "node").GetResourceSpans(), 100)
	if len(x.spans) != 6 {
		t.Fatalf("spans = %d", len(x.spans))
	}
	segments := 0
	for _, s := range x.spans {
		if s.IsSegment {
			segments++
		}
	}
	// The job, the request without a client span, and the one called from the job.
	if segments != 3 {
		t.Errorf("segments = %d", segments)
	}
	x.mergeFailures()
	got := titles(x.errorEvents())
	// Node's stack does not carry an error's cause, so a wrapper with its own message stays apart.
	want := []string{"Error: checkout failed", "Error: checkout failed", "PaymentError: card declined for order 1007", "PaymentError: card declined for order 1007"}
	if !slices.Equal(got, want) {
		t.Errorf("titles = %v", got)
	}
}

func TestGoExport(t *testing.T) {
	x := readExport(fixture(t, "go").GetResourceSpans(), 100)
	x.mergeFailures()
	events := x.errorEvents()
	if got := titles(events); !slices.Equal(got, []string{"a", "card declined for order 1007", "panic: assignment to entry in nil map"}) {
		t.Fatalf("titles = %v", got)
	}
	var declined *event.Event
	for _, e := range events {
		if len(e.Exceptions) == 2 {
			declined = e
		}
	}
	if declined == nil || declined.Exceptions[1].Value != "checkout failed: card declined for order 1007" ||
		declined.Exceptions[0].Type != "" || declined.Extra["exception.type"] != "*fmt.wrapError" ||
		declined.Exceptions[0].Stacktrace == nil || declined.Platform != "go" {
		t.Fatalf("wrapped error = %+v", declined)
	}
	if r := grouping.Group(declined); r.Culprit != "main in charge" {
		t.Errorf("culprit = %+v", r)
	}
}

func TestJavaExport(t *testing.T) {
	x := readExport(fixture(t, "java").GetResourceSpans(), 100)
	x.mergeFailures()
	got := titles(x.errorEvents())
	want := []string{
		`Shop.PaymentException: card declined for order 1007`,
		`java.io.EOFException: EOF reached while reading`,
		// The client retried, so the same failure was recorded by two requests of one trace.
		`java.lang.NullPointerException: Cannot invoke "Object.toString()" because "<local1>" is null`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("titles = %v", got)
	}
}

func TestExportLimits(t *testing.T) {
	x := readExport(fixture(t, "java").GetResourceSpans(), 2)
	if len(x.spans) != 2 || x.rejected != 4 {
		t.Errorf("spans %d, rejected %d", len(x.spans), x.rejected)
	}
	data := &tracepb.TracesData{ResourceSpans: []*tracepb.ResourceSpans{{ScopeSpans: []*tracepb.ScopeSpans{{Spans: []*tracepb.Span{
		{TraceId: make([]byte, 16), SpanId: []byte{1, 2, 3, 4, 5, 6, 7, 8}, StartTimeUnixNano: 1},
		{TraceId: []byte("0123456789abcdef"), SpanId: []byte{1}, StartTimeUnixNano: 1},
		{TraceId: []byte("0123456789abcdef"), SpanId: []byte("01234567")},
		{TraceId: []byte("0123456789abcdef"), SpanId: []byte("01234567"), StartTimeUnixNano: uint64(time.Second), Name: "a\x00b\xff"},
	}}}}}}
	x = readExport(data.GetResourceSpans(), 10)
	if len(x.spans) != 1 || x.rejected != 3 || x.spans[0].Name != "ab" || !x.spans[0].IsSegment || x.spans[0].Op != "" {
		t.Errorf("spans %+v, rejected %d", x.spans, x.rejected)
	}
}

func TestMergeFailures(t *testing.T) {
	exception := func(id, parent byte, typ, value, stack string) *tracepb.Span {
		s := &tracepb.Span{
			TraceId: []byte("0123456789abcdef"), SpanId: []byte{1, 1, 1, 1, 1, 1, 1, id}, StartTimeUnixNano: 1, Flags: flagRemoteKnown,
			Events: []*tracepb.Span_Event{{Name: "exception", Attributes: kvs("exception.type", typ, "exception.message", value, "exception.stacktrace", stack)}},
		}
		if parent > 0 {
			s.ParentSpanId = []byte{1, 1, 1, 1, 1, 1, 1, parent}
		}
		return s
	}
	run := func(lang string, spans ...*tracepb.Span) []*event.Event {
		x := readExport([]*tracepb.ResourceSpans{{
			Resource:   resourceOf("telemetry.sdk.language", lang),
			ScopeSpans: []*tracepb.ScopeSpans{{Spans: spans}},
		}}, 10)
		x.mergeFailures()
		return x.errorEvents()
	}
	// The same exception recorded by each span it passed through, innermost last in the export.
	events := run("ruby",
		exception(1, 0, "Timeout", "db took too long", ""),
		exception(2, 1, "Timeout", "db took too long", ""),
		exception(3, 2, "Timeout", "db took too long", ""),
	)
	if len(events) != 1 || len(events[0].Exceptions) != 1 || events[0].SpanID != "0101010101010101" {
		t.Errorf("repeated = %+v", events)
	}
	// Errors that do not carry one another stay apart; siblings failing alike are one failure
	// of the trace.
	if events := run("ruby", exception(1, 0, "A", "first failure", ""), exception(2, 1, "B", "second failure", ""), exception(3, 1, "B", "second failure", "")); len(events) != 2 {
		t.Errorf("unrelated = %d events", len(events))
	}
	// A short message is not taken for a quote.
	if events := run("go", exception(1, 0, "*fmt.wrapError", "save: EOF", ""), exception(2, 1, "*errors.errorString", "EOF", "")); len(events) != 2 {
		t.Errorf("short message merged: %d events", len(events))
	}
	// A stack no parser reads is kept on the event.
	if e := run("ruby", exception(1, 0, "RuntimeError", "boom", "app.rb:3:in `boom'"))[0]; e.Extra["exception.stacktrace"] != "app.rb:3:in `boom'" ||
		e.Exceptions[0].Stacktrace != nil || e.Platform != "ruby" {
		t.Errorf("unparsed = %+v", e)
	}
	if strings.Count(run("", exception(1, 0, "E", "x", ""))[0].Platform, "other") != 1 {
		t.Error("platform of an unknown language")
	}
}

func TestSplitExport(t *testing.T) {
	trace := []byte("0123456789abcdef")
	server := &tracepb.Span{TraceId: trace, SpanId: []byte("server01"), StartTimeUnixNano: 1, Kind: tracepb.Span_SPAN_KIND_SERVER}
	query := &tracepb.Span{
		TraceId: trace, SpanId: []byte("query001"), ParentSpanId: []byte("server01"), StartTimeUnixNano: 2,
		Kind:   tracepb.Span_SPAN_KIND_CLIENT,
		Events: []*tracepb.Span_Event{{Name: "exception", TimeUnixNano: 3, Attributes: kvs("exception.type", "Timeout", "exception.message", "db took too long")}},
	}
	export := func(spans ...*tracepb.Span) *export {
		return readExport([]*tracepb.ResourceSpans{{
			Resource:   resourceOf("telemetry.sdk.language", "ruby"),
			ScopeSpans: []*tracepb.ScopeSpans{{Spans: spans}},
		}}, 10)
	}

	// A child sent before its parent ended is left for the store to place.
	early := export(query)
	if sp := early.spans[0]; sp.IsSegment || sp.SegmentID != "" {
		t.Errorf("child alone = %+v", sp)
	}
	together := export(server, query)
	if sp := spanNamed(t, together, "span"); !sp.IsSegment {
		t.Errorf("server = %+v", sp)
	}
	// The exception keeps its ID wherever it sits in the export.
	a, b := early.errorEvents(), together.errorEvents()
	if len(a) != 1 || len(b) != 1 || a[0].EventID != b[0].EventID {
		t.Errorf("event IDs differ: %v, %v", a, b)
	}
}

func TestExceptionLimits(t *testing.T) {
	trace := []byte("0123456789abcdef")
	var spans []*tracepb.Span
	for i := range 2000 {
		s := &tracepb.Span{TraceId: trace, SpanId: []byte(fmt.Sprintf("%08d", i)), StartTimeUnixNano: 1, Flags: flagRemoteKnown}
		if i > 0 {
			s.ParentSpanId = []byte(fmt.Sprintf("%08d", i-1))
		}
		for j := range 20 {
			s.Events = append(s.Events, &tracepb.Span_Event{Name: "exception", Attributes: kvs("exception.type", "E", "exception.message", fmt.Sprintf("failure %d in span %d", j, i))})
		}
		spans = append(spans, s)
	}
	x := readExport([]*tracepb.ResourceSpans{{ScopeSpans: []*tracepb.ScopeSpans{{Spans: spans}}}}, 10000)
	if len(x.failures) != maxFailures || x.failures[maxSpanFailures].span != 1 {
		t.Fatalf("failures = %d, the 17th from span %d", len(x.failures), x.failures[maxSpanFailures].span)
	}
	x.mergeFailures()
	for _, e := range x.errorEvents() {
		if len(e.Exceptions) > maxChain {
			t.Fatalf("chain of %d", len(e.Exceptions))
		}
	}
}
