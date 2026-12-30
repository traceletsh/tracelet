package otlp

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	collogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	"google.golang.org/protobuf/proto"

	"github.com/traceletsh/tracelet/internal/ingest"
	"github.com/traceletsh/tracelet/internal/logs"
	"github.com/traceletsh/tracelet/internal/scrub"
)

var (
	logsReceived = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	testLimits   = logs.Limits{MaxBodySize: 8192, MaxAttributes: 128}
)

// The log fixtures are exports the same SDKs sent, with machine details taken out: Python's
// logging handler, inside a request and outside any span; Node's logs API; Go's slog through
// otelslog; and java.util.logging through the Java agent.
func logsFixture(t *testing.T, name string) *logspb.LogsData {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + "-logs.json")
	if err != nil {
		t.Fatal(err)
	}
	data := &logspb.LogsData{}
	if err := decode(b, encodingJSON, data); err != nil {
		t.Fatal(err)
	}
	return data
}

func readFixtureLogs(t *testing.T, name string) []logs.Record {
	t.Helper()
	records, rejected := readLogs(logsFixture(t, name).GetResourceLogs(), logsReceived, testLimits, 100)
	if rejected != 0 {
		t.Fatalf("%s: %d rejected", name, rejected)
	}
	return records
}

func TestPythonLogs(t *testing.T) {
	got := readFixtureLogs(t, "python")
	if len(got) != 6 {
		t.Fatalf("%d records", len(got))
	}
	r := got[0]
	if r.Body != "Checkout started for order 1007" || r.Pattern != "Checkout started for order {}" || r.Severity != 9 ||
		r.SeverityText != "INFO" || r.Logger != "shop.orders" || r.Service != "shop" || r.Release != "2.0.0" ||
		r.Environment != "production" || len(r.TraceID) != 32 || len(r.SpanID) != 16 || r.Source != logs.SourceOTLP ||
		r.Time.Year() != 2026 || r.Attributes != nil {
		t.Errorf("record = %+v", r)
	}
	if r.Resource["telemetry.sdk.language"] != "python" || r.Resource["service.name"] != nil {
		t.Errorf("resource = %v", r.Resource)
	}
	if e := got[1]; e.Level() != logs.LevelError || e.Attributes["exception.type"] != "KeyError" ||
		!strings.Contains(e.Attributes["exception.stacktrace"].(string), "Traceback") {
		t.Errorf("error record = %+v", e)
	}
	// Records written outside a span carry no trace.
	if out := got[3]; out.Body != "queue depth 812 over 500" || out.TraceID != "" || out.SpanID != "" || out.Logger != "shop.jobs" ||
		out.Level() != logs.LevelWarn {
		t.Errorf("outside a span = %+v", out)
	}
}

func TestNodeLogs(t *testing.T) {
	got := readFixtureLogs(t, "node")
	if len(got) != 6 {
		t.Fatalf("%d records", len(got))
	}
	if r := got[0]; r.Attributes["order.id"] != int64(1007) || r.Logger != "web.orders" || r.Service != "web" ||
		r.Resource["process.runtime.name"] != "nodejs" {
		t.Errorf("record = %+v", r)
	}
	if r := got[4]; r.Severity != 13 || r.SeverityText != "" || r.TraceID != "" {
		t.Errorf("record without severity text = %+v", r)
	}
	// A structured body is kept as JSON, at info when the logger named no severity.
	if r := got[5]; r.Body != `{"kind":"map body","n":3}` || r.Severity != logs.LevelInfo.Severity() {
		t.Errorf("map body = %+v", r)
	}
}

func TestGoLogs(t *testing.T) {
	got := readFixtureLogs(t, "go")
	if len(got) != 3 || got[0].TraceID != "" || got[1].TraceID == "" || got[0].Attributes["attempt"] != int64(2) {
		t.Fatalf("records = %+v", got)
	}
	if db, ok := got[2].Attributes["db"].(map[string]any); !ok || db["ms"] != int64(812) {
		t.Errorf("slog group = %v", got[2].Attributes)
	}
}

func TestJavaLogs(t *testing.T) {
	got := readFixtureLogs(t, "java")
	if len(got) != 3 || got[1].SeverityText != "SEVERE" || got[1].Level() != logs.LevelError || got[2].Level() != logs.LevelWarn {
		t.Fatalf("records = %+v", got)
	}
}

func oneLog(lr *logspb.LogRecord, scope *commonpb.InstrumentationScope) []*logspb.ResourceLogs {
	return []*logspb.ResourceLogs{{
		Resource:  resourceOf("service.name", "unknown_service:python", "telemetry.sdk.language", "python"),
		ScopeLogs: []*logspb.ScopeLogs{{Scope: scope, LogRecords: []*logspb.LogRecord{lr}}},
	}}
}

func TestLogMapping(t *testing.T) {
	at := logsReceived.Add(-time.Minute)
	nanos := func(t time.Time) uint64 { return uint64(t.UnixNano()) }
	for name, c := range map[string]struct {
		record *logspb.LogRecord
		check  func(logs.Record) bool
	}{
		"observed time": {&logspb.LogRecord{ObservedTimeUnixNano: nanos(at)}, func(r logs.Record) bool { return r.Time.Equal(at) }},
		"no time":       {&logspb.LogRecord{}, func(r logs.Record) bool { return r.Time.Equal(logsReceived) }},
		"time far ahead": {
			&logspb.LogRecord{TimeUnixNano: nanos(logsReceived.Add(2 * time.Hour))},
			func(r logs.Record) bool { return r.Time.Equal(logsReceived) },
		},
		"severity from text": {&logspb.LogRecord{SeverityText: "warning"}, func(r logs.Record) bool { return r.Severity == 13 }},
		"severity out of range": {
			&logspb.LogRecord{SeverityNumber: 30, SeverityText: "nonsense"},
			func(r logs.Record) bool { return r.Severity == logs.LevelInfo.Severity() },
		},
		"event name": {&logspb.LogRecord{EventName: "user.login"}, func(r logs.Record) bool { return r.Attributes["event.name"] == "user.login" }},
		"invalid IDs": {
			&logspb.LogRecord{TraceId: make([]byte, 16), SpanId: []byte{1, 2}},
			func(r logs.Record) bool { return r.TraceID == "" && r.SpanID == "" },
		},
		"long body": {&logspb.LogRecord{Body: str(strings.Repeat("é", 10))}, func(r logs.Record) bool { return r.Body == "éééé" }},
		"long map body": {
			&logspb.LogRecord{Body: array(str("abcdefgh"))},
			func(r logs.Record) bool { return r.Body == `["abcdefg` },
		},
		"too many attributes": {
			&logspb.LogRecord{Attributes: kvs("c", "3", "a", "1", "b", "2")},
			func(r logs.Record) bool {
				return len(r.Attributes) == 2 && r.Attributes["a"] == "1" && r.Attributes["b"] == "2"
			},
		},
		"unnamed service": {&logspb.LogRecord{}, func(r logs.Record) bool { return r.Service == "" && r.Logger == "py.app" }},
	} {
		got, _ := readLogs(oneLog(c.record, &commonpb.InstrumentationScope{Name: "py.app"}), logsReceived, logs.Limits{MaxBodySize: 9, MaxAttributes: 2}, 10)
		if len(got) != 1 || !c.check(got[0]) {
			t.Errorf("%s: %+v", name, got)
		}
	}

	got, _ := readLogs(oneLog(&logspb.LogRecord{}, &commonpb.InstrumentationScope{Name: "py.app", Version: "1.2"}), logsReceived, testLimits, 10)
	if got[0].Attributes["otel.scope.version"] != "1.2" {
		t.Errorf("scope version = %v", got[0].Attributes)
	}
	if got, rejected := readLogs(logsFixture(t, "node").GetResourceLogs(), logsReceived, testLimits, 4); len(got) != 4 || rejected != 2 {
		t.Errorf("limit: kept %d, rejected %d", len(got), rejected)
	}
}

func TestLogs(t *testing.T) {
	h := newHarness(t, 0)
	w := h.post("/v1/logs", "good", "application/json", readFixture(t, "node-logs"))
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "{}" {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if len(h.logs.records) != 6 || h.logs.records[0].ProjectID != 7 || h.logs.records[0].ReceivedAt.IsZero() || len(h.queue.events) != 0 {
		t.Fatalf("records = %+v", h.logs.records)
	}

	b, _ := proto.Marshal(logsFixture(t, "python"))
	h.handler.MaxLogs = 4
	w = h.post("/v1/logs", "good", "application/x-protobuf", b)
	var resp collogspb.ExportLogsServiceResponse
	if w.Code != http.StatusOK || proto.Unmarshal(w.Body.Bytes(), &resp) != nil || resp.GetPartialSuccess().GetRejectedLogRecords() != 2 ||
		!strings.Contains(resp.GetPartialSuccess().GetErrorMessage(), "limit of one export") || len(h.logs.records) != 10 {
		t.Errorf("partial success: %d %v", w.Code, resp.GetPartialSuccess())
	}

	h = newHarness(t, 0)
	h.limiter.deny = []ingest.Category{ingest.CategoryLogs}
	w = h.post("/v1/logs", "good", "application/json", readFixture(t, "go-logs"))
	var body struct {
		PartialSuccess struct {
			RejectedLogRecords string `json:"rejectedLogRecords"`
			ErrorMessage       string `json:"errorMessage"`
		} `json:"partialSuccess"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.PartialSuccess.RejectedLogRecords != "3" ||
		!strings.Contains(body.PartialSuccess.ErrorMessage, "rate limit") || len(h.logs.records) != 0 {
		t.Errorf("rate limited: %d %s", w.Code, w.Body)
	}

	if w := h.post("/v1/logs", "good", "application/json", []byte("{")); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Log records") {
		t.Errorf("bad json: %d %s", w.Code, w.Body)
	}
}

func TestLogsScrubbed(t *testing.T) {
	h := newHarness(t, 0)
	data := &logspb.LogsData{ResourceLogs: oneLog(&logspb.LogRecord{
		Body:       str("paid with 4111111111111111"),
		Attributes: kvs("password", "hunter2"),
	}, nil)}
	b, _ := proto.Marshal(data)
	if w := h.post("/v1/logs", "scrub", "application/x-protobuf", b); w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	if r := h.logs.records[0]; r.Body != "paid with "+scrub.Filtered || r.Attributes["password"] != scrub.Filtered {
		t.Errorf("record = %+v", r.Record)
	}
	if w := h.post("/v1/logs", "good", "application/x-protobuf", b); w.Code != http.StatusOK || h.logs.records[1].Attributes["password"] != "hunter2" {
		t.Errorf("not scrubbed: %+v", h.logs.records[1].Record)
	}
}

func TestGRPCLogs(t *testing.T) {
	h := newHarness(t, 0)
	client := collogspb.NewLogsServiceClient(dial(t, h))
	resp, err := client.Export(withKey(t, "good"), &collogspb.ExportLogsServiceRequest{ResourceLogs: logsFixture(t, "java").GetResourceLogs()})
	if err != nil || resp.GetPartialSuccess() != nil || len(h.logs.records) != 3 {
		t.Fatalf("export = %v, %v, %d records", resp, err, len(h.logs.records))
	}
	h.handler.MaxLogs = 1
	resp, err = client.Export(withKey(t, "good"), &collogspb.ExportLogsServiceRequest{ResourceLogs: logsFixture(t, "java").GetResourceLogs()})
	if err != nil || resp.GetPartialSuccess().GetRejectedLogRecords() != 2 {
		t.Errorf("partial success = %v, %v", resp, err)
	}
	if !strings.Contains(h.logs.records[0].Body, "Checkout") {
		t.Errorf("first record = %+v", h.logs.records[0].Record)
	}
}
