package sentry

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/logs"
	"github.com/traceletsh/tracelet/internal/queue"
)

// Captured from SDKs, with thread and process IDs left out and the host renamed.
const (
	// sentry-go 0.50.1: logger.Info().String(...).Emitf, then logger.Error().Emit.
	goLogs = `{"items":[{"timestamp":"2026-12-30T10:39:10.453161+01:00","trace_id":"8172bb46168465d27e3238623292f526","level":"info","severity_number":9,"body":"processed 12 jobs","attributes":{"queue":{"value":"emails","type":"string"},"sentry.environment":{"value":"production","type":"string"},"sentry.message.parameters.0":{"value":"12","type":"string"},"sentry.message.template":{"value":"processed %d jobs","type":"string"},"sentry.release":{"value":"worker@0.3.0","type":"string"},"sentry.sdk.name":{"value":"sentry.go","type":"string"},"sentry.sdk.version":{"value":"0.50.1","type":"string"},"sentry.server.address":{"value":"worker-host","type":"string"}}},{"timestamp":"2026-12-30T10:39:10.453165+01:00","trace_id":"8172bb46168465d27e3238623292f526","level":"error","severity_number":17,"body":"smtp timeout","attributes":{"sentry.environment":{"value":"production","type":"string"},"sentry.release":{"value":"worker@0.3.0","type":"string"},"sentry.sdk.name":{"value":"sentry.go","type":"string"},"sentry.sdk.version":{"value":"0.50.1","type":"string"},"sentry.server.address":{"value":"worker-host","type":"string"}}}]}`
	// sentry_sdk 2.61.1 with enable_logs: sentry_sdk.logger.info, then the stdlib logging integration.
	pythonLogs = `{"version": 2, "items": [{"timestamp": 1798622527.169219, "trace_id": "f82ea819e6be42afb12e6c6359c24136", "span_id": "a560905fb698b619", "level": "info", "body": "Order 42 placed for 19.5", "attributes": {"sentry.message.parameter.order_id": {"value": 42, "type": "integer"}, "sentry.message.parameter.amount": {"value": 19.5, "type": "double"}, "sentry.message.template": {"value": "Order {order_id} placed for {amount}", "type": "string"}, "sentry.sdk.name": {"value": "sentry.python.flask", "type": "string"}, "sentry.sdk.version": {"value": "2.61.1", "type": "string"}, "server.address": {"value": "shop-host", "type": "string"}, "sentry.environment": {"value": "production", "type": "string"}, "sentry.release": {"value": "shop@2.0.0", "type": "string"}, "sentry.severity_number": {"value": 9, "type": "integer"}, "sentry.severity_text": {"value": "info", "type": "string"}}}, {"timestamp": 1798622527.170131, "trace_id": "f82ea819e6be42afb12e6c6359c24136", "span_id": "a560905fb698b619", "level": "info", "body": "stdlib info hello", "attributes": {"sentry.origin": {"value": "auto.log.stdlib", "type": "string"}, "sentry.message.parameter.0": {"value": "hello", "type": "string"}, "sentry.message.template": {"value": "stdlib info %s", "type": "string"}, "code.line.number": {"value": 10, "type": "integer"}, "code.file.path": {"value": "py_logs.py", "type": "string"}, "code.function.name": {"value": "<module>", "type": "string"}, "thread.name": {"value": "MainThread", "type": "string"}, "process.executable.name": {"value": "MainProcess", "type": "string"}, "logger.name": {"value": "shop.orders", "type": "string"}, "sentry.sdk.name": {"value": "sentry.python.flask", "type": "string"}, "sentry.sdk.version": {"value": "2.61.1", "type": "string"}, "server.address": {"value": "shop-host", "type": "string"}, "sentry.environment": {"value": "production", "type": "string"}, "sentry.release": {"value": "shop@2.0.0", "type": "string"}, "sentry.severity_number": {"value": 9, "type": "integer"}, "sentry.severity_text": {"value": "info", "type": "string"}}}]}`
	// @sentry/node 11.30 with enableLogs: Sentry.logger.info with fmt, then console.warn.
	nodeLogs = `{"version": 2, "items": [{"timestamp": 1798622528.6619346, "level": "info", "body": "User u-7 signed in", "trace_id": "6e400e95ee9e4c17a144527aacee0f43", "severity_number": 9, "attributes": {"plan": {"value": "pro", "type": "string"}, "sentry.release": {"value": "api@1.0.0", "type": "string"}, "sentry.environment": {"value": "production", "type": "string"}, "sentry.sdk.name": {"value": "sentry.javascript.node", "type": "string"}, "sentry.sdk.version": {"value": "11.30.0", "type": "string"}, "sentry.message.template": {"value": "User %s signed in", "type": "string"}, "sentry.message.parameter.0": {"value": "u-7", "type": "string"}, "sentry.trace.parent_span_id": {"value": "8a2dd30cbd9a34e4", "type": "string"}, "server.address": {"value": "api-host", "type": "string"}, "sentry.timestamp.sequence": {"value": 0, "type": "integer"}}}, {"timestamp": 1798622528.6637473, "level": "warn", "body": "console warning 12", "trace_id": "6e400e95ee9e4c17a144527aacee0f43", "severity_number": 13, "attributes": {"sentry.origin": {"value": "auto.log.console", "type": "string"}, "sentry.message.template": {"value": "console warning {}", "type": "string"}, "sentry.message.parameter.0": {"value": 12, "type": "integer"}, "sentry.release": {"value": "api@1.0.0", "type": "string"}, "sentry.environment": {"value": "production", "type": "string"}, "sentry.sdk.name": {"value": "sentry.javascript.node", "type": "string"}, "sentry.sdk.version": {"value": "11.30.0", "type": "string"}, "sentry.trace.parent_span_id": {"value": "8a2dd30cbd9a34e4", "type": "string"}, "server.address": {"value": "api-host", "type": "string"}, "sentry.timestamp.sequence": {"value": 0, "type": "integer"}}}]}`
)

var logsReceived = time.Date(2026, 12, 30, 9, 22, 10, 0, time.UTC)

var testLogLimits = logs.Limits{MaxBodySize: 8192, MaxAttributes: 128}

func TestLogItemsPython(t *testing.T) {
	got := logItems([]byte(pythonLogs), logsReceived, testLogLimits)
	if len(got) != 2 {
		t.Fatalf("records = %+v", got)
	}
	r := got[0]
	want := logs.Record{
		Time:         time.Unix(1798622527, 169219000).UTC(),
		TraceID:      "f82ea819e6be42afb12e6c6359c24136",
		SpanID:       "a560905fb698b619",
		Severity:     9,
		SeverityText: "info",
		Body:         "Order 42 placed for 19.5",
		Template:     "Order {order_id} placed for {amount}",
		Pattern:      "Order {order_id} placed for {amount}",
		Release:      "shop@2.0.0",
		Environment:  "production",
		Attributes: map[string]any{
			"message.parameter.order_id": json.Number("42"),
			"message.parameter.amount":   json.Number("19.5"),
			"server.address":             "shop-host",
		},
		Source: logs.SourceSentry,
	}
	if !reflect.DeepEqual(r, want) {
		t.Errorf("record =\n%+v\nwant\n%+v", r, want)
	}
	if s := got[1]; s.Logger != "shop.orders" || s.Attributes["code.file.path"] != "py_logs.py" ||
		s.Attributes["logger.name"] != nil || s.Attributes["sentry.origin"] != nil {
		t.Errorf("stdlib record = %+v", s)
	}
}

func TestLogItemsNode(t *testing.T) {
	got := logItems([]byte(nodeLogs), logsReceived, testLogLimits)
	if len(got) != 2 {
		t.Fatalf("records = %+v", got)
	}
	if r := got[0]; r.SpanID != "8a2dd30cbd9a34e4" || r.Template != "User %s signed in" || r.Attributes["plan"] != "pro" ||
		r.Attributes["sentry.timestamp.sequence"] != nil || r.Release != "api@1.0.0" {
		t.Errorf("record = %+v", r)
	}
	if r := got[1]; r.Severity != 13 || r.Level() != logs.LevelWarn || r.Pattern != "console warning {}" {
		t.Errorf("console record = %+v", r)
	}
}

func TestLogItemsGo(t *testing.T) {
	got := logItems([]byte(goLogs), logsReceived, testLogLimits)
	if len(got) != 2 {
		t.Fatalf("records = %+v", got)
	}
	want := map[string]any{"queue": "emails", "message.parameter.0": "12", "server.address": "worker-host"}
	if r := got[0]; !reflect.DeepEqual(r.Attributes, want) || r.Template != "processed %d jobs" ||
		!r.Time.Equal(time.Date(2026, 12, 30, 9, 39, 10, 453161000, time.UTC)) || r.Release != "worker@0.3.0" {
		t.Errorf("record = %+v", r)
	}
	if r := got[1]; r.Level() != logs.LevelError || r.Pattern != "smtp timeout" {
		t.Errorf("error record = %+v", r)
	}
}

func TestLogItemsLimits(t *testing.T) {
	payload := `{"items": [
		{"timestamp": 1798622527, "level": "warning", "body": "` + strings.Repeat("x", 100) + `", "attributes": {
			"a": {"value": 1, "type": "integer"}, "b": {"value": true, "type": "boolean"}, "c": {"value": "z", "type": "string"}}},
		{"level": "loud", "body": "order 77 failed", "timestamp": 4102444800, "trace_id": "nope"},
		{"severity_number": 30, "level": "error", "body": "x"},
		"not an object"
	]}`
	got := logItems([]byte(payload), logsReceived, logs.Limits{MaxBodySize: 10, MaxAttributes: 2})
	if len(got) != 3 {
		t.Fatalf("records = %+v", got)
	}
	if r := got[0]; len(r.Body) != 10 || r.Severity != 13 || len(r.Attributes) != 2 || r.Attributes["c"] != nil {
		t.Errorf("limited record = %+v", r)
	}
	if r := got[1]; !r.Time.Equal(logsReceived) || r.Severity != 9 || r.TraceID != "" || r.Pattern != "order {} f" {
		t.Errorf("record from the future = %+v", r)
	}
	if r := got[2]; r.Severity != 17 {
		t.Errorf("out of range severity = %+v", r)
	}
	if got := logItems([]byte(`{"items": [{"body": "a\u0000b"}]}`), logsReceived, testLogLimits); got[0].Body != "ab" {
		t.Errorf("NUL kept: %q", got[0].Body)
	}
	for _, bad := range []string{`[]`, `{"items": 3}`, `nope`} {
		if got := logItems([]byte(bad), logsReceived, testLogLimits); len(got) != 0 {
			t.Errorf("%s: %+v", bad, got)
		}
	}
}

func TestEnvelopeLogs(t *testing.T) {
	h := newHarness(t)
	body := `{}` + "\n" + `{"type":"log","item_count":2,"content_type":"application/vnd.sentry.items.log+json"}` + "\n" + nodeLogs + "\n"
	if w := h.do(post("/api/42/envelope/", fixtureKey, body)); w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if len(h.records.records) != 2 || h.records.records[0].ProjectID != fixtureProject || h.records.records[0].ReceivedAt.IsZero() {
		t.Fatalf("records = %+v", h.records.records)
	}

	big := `{"items": [{"level": "info", "body": "` + strings.Repeat("x", int(testLimits.MaxEventSize)) + `"}]}`
	w := h.do(post("/api/42/envelope/", fixtureKey, envelope(
		eventItem(`{"event_id":"`+eventID+`","message":"boom"}`),
		"{\"type\":\"log\"}\n"+big,
	)))
	if w.Code != http.StatusOK || len(h.queue.events) != 1 || len(h.records.records) != 2 {
		t.Fatalf("oversized logs: status %d, events %d, records %d", w.Code, len(h.queue.events), len(h.records.records))
	}

	h.records.err = queue.ErrFull
	w = h.do(post("/api/42/envelope/", fixtureKey, body))
	if w.Code != http.StatusTooManyRequests || w.Header().Get("X-Sentry-Rate-Limits") != "1:log_item:organization" {
		t.Errorf("busy: status %d, limits %q", w.Code, w.Header().Get("X-Sentry-Rate-Limits"))
	}
	h.records.err = errors.New("disk full")
	if w := h.do(post("/api/42/envelope/", fixtureKey, body)); w.Code != http.StatusServiceUnavailable {
		t.Errorf("failed write: status %d", w.Code)
	}
}
