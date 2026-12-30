package otlp

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	spb "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/traceletsh/tracelet/internal/config"
	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/ingest"
	"github.com/traceletsh/tracelet/internal/queue"
	"github.com/traceletsh/tracelet/internal/store"
)

func kvs(pairs ...string) []*commonpb.KeyValue {
	var out []*commonpb.KeyValue
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			out = append(out, &commonpb.KeyValue{Key: pairs[i], Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: pairs[i+1]}}})
		}
	}
	return out
}

func resourceOf(pairs ...string) *resourcepb.Resource {
	return &resourcepb.Resource{Attributes: kvs(pairs...)}
}

type fakeKeys map[string]store.IngestKey

func (k fakeKeys) Get(_ context.Context, pk string) (store.IngestKey, bool, error) {
	key, ok := k[pk]
	return key, ok, nil
}

// fakeLimiter refuses the categories in deny.
type fakeLimiter struct{ deny []ingest.Category }

func (l *fakeLimiter) Allow(_ int64, c ingest.Category, _ *store.RateLimit, _ int) (bool, time.Duration) {
	return !slices.Contains(l.deny, c), time.Minute
}

type fakeQueue struct {
	events []store.QueuedEvent
	err    error
}

func (q *fakeQueue) Write(_ context.Context, events []store.QueuedEvent) error {
	if q.err != nil {
		return q.err
	}
	q.events = append(q.events, events...)
	return nil
}

type fakeSpans struct {
	spans []store.Span
	err   error
}

func (s *fakeSpans) Write(_ context.Context, spans []store.Span) error {
	if s.err != nil {
		return s.err
	}
	s.spans = append(s.spans, spans...)
	return nil
}

type fakeLogs struct {
	records []store.Log
}

func (l *fakeLogs) Write(_ context.Context, records []store.Log) error {
	l.records = append(l.records, records...)
	return nil
}

type harness struct {
	gate    *ingest.Gate
	handler *Handler
	mux     *http.ServeMux
	queue   *fakeQueue
	spans   *fakeSpans
	logs    *fakeLogs
	limiter *fakeLimiter
}

func newHarness(t *testing.T, maxSpans int) *harness {
	t.Helper()
	h := &harness{gate: ingest.NewGate(1, 0), mux: http.NewServeMux(), queue: &fakeQueue{}, spans: &fakeSpans{}, logs: &fakeLogs{}, limiter: &fakeLimiter{}}
	h.handler = New(Options{
		Keys: fakeKeys{
			"good":  {ID: 1, ProjectID: 7, Active: true},
			"off":   {ID: 2, ProjectID: 7},
			"scrub": {ID: 3, ProjectID: 7, Active: true, Scrub: true},
		},
		Limiter:   h.limiter,
		Queue:     h.queue,
		Spans:     h.spans,
		Logs:      h.logs,
		Limits:    config.Ingest{MaxCompressedSize: 1 << 20, MaxDecompressedSize: 4 << 20},
		MaxSpans:  maxSpans,
		LogLimits: testLimits,
		Gate:      h.gate,
		Logger:    slog.New(slog.DiscardHandler),
	})
	h.handler.Register(h.mux)
	return h
}

func (h *harness) post(path, key, contentType string, body []byte, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	if key != "" {
		r.Header.Set("x-tracelet-key", key)
	}
	r.Header.Set("Content-Type", contentType)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.mux.ServeHTTP(w, r)
	return w
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTraces(t *testing.T) {
	h := newHarness(t, 0)
	w := h.post("/v1/traces", "good", "application/json", readFixture(t, "python"))
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "{}" || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if len(h.spans.spans) != 5 || h.spans.spans[0].ProjectID != 7 || h.spans.spans[0].ReceivedAt.IsZero() {
		t.Fatalf("spans = %+v", h.spans.spans)
	}
	if len(h.queue.events) != 2 || h.queue.events[0].Kind != store.KindEvent || h.queue.events[0].ProjectID != 7 {
		t.Fatalf("events = %+v", h.queue.events)
	}
	e, err := event.FromQueue(h.queue.events[0].Payload, 7, time.Now())
	if err != nil || e.EventID != h.queue.events[0].EventID || !e.RootCause || len(e.Exceptions) != 2 {
		t.Errorf("queued event = %+v, %v", e, err)
	}

	// The same export again, as protobuf and gzipped, makes the same event IDs.
	data := fixture(t, "python")
	b, _ := proto.Marshal(data)
	var zipped bytes.Buffer
	zw := gzip.NewWriter(&zipped)
	_, _ = zw.Write(b)
	_ = zw.Close()
	w = h.post("/v1/traces", "good", "application/x-protobuf", zipped.Bytes(), "Content-Encoding", "gzip")
	if w.Code != http.StatusOK || w.Body.Len() != 0 || w.Header().Get("Content-Type") != "application/x-protobuf" {
		t.Fatalf("protobuf: status %d: %q", w.Code, w.Body)
	}
	if len(h.queue.events) != 4 || h.queue.events[2].EventID != h.queue.events[0].EventID {
		t.Errorf("retried export made new IDs: %+v", h.queue.events)
	}
}

func TestPartialSuccess(t *testing.T) {
	h := newHarness(t, 2)
	w := h.post("/v1/traces", "good", "application/json", readFixture(t, "java"))
	var body struct {
		PartialSuccess struct {
			RejectedSpans string `json:"rejectedSpans"`
			ErrorMessage  string `json:"errorMessage"`
		} `json:"partialSuccess"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.PartialSuccess.RejectedSpans != "4" ||
		!strings.Contains(body.PartialSuccess.ErrorMessage, "4 spans") || len(h.spans.spans) != 2 {
		t.Errorf("status %d: %s", w.Code, w.Body)
	}

	b, _ := proto.Marshal(fixture(t, "java"))
	w = h.post("/v1/traces", "good", "application/x-protobuf", b)
	var resp coltracepb.ExportTraceServiceResponse
	if w.Code != http.StatusOK || proto.Unmarshal(w.Body.Bytes(), &resp) != nil || resp.GetPartialSuccess().GetRejectedSpans() != 4 {
		t.Errorf("protobuf partial success: %d %x", w.Code, w.Body)
	}

	h = newHarness(t, 0)
	h.limiter.deny = []ingest.Category{ingest.CategoryErrors}
	w = h.post("/v1/traces", "good", "application/json", readFixture(t, "java"))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "rate limit") || len(h.queue.events) != 0 || len(h.spans.spans) != 6 {
		t.Errorf("errors rate limited: status %d: %s, events %d", w.Code, w.Body, len(h.queue.events))
	}

	h = newHarness(t, 0)
	h.limiter.deny = []ingest.Category{ingest.CategorySpans}
	w = h.post("/v1/traces", "good", "application/json", readFixture(t, "java"))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"rejectedSpans":"6"`) || len(h.queue.events) == 0 || len(h.spans.spans) != 0 {
		t.Errorf("spans rate limited: status %d: %s, events %d, spans %d", w.Code, w.Body, len(h.queue.events), len(h.spans.spans))
	}
}

func TestFailures(t *testing.T) {
	h := newHarness(t, 0)
	fixture := readFixture(t, "node")
	for name, c := range map[string]struct {
		path, key, contentType string
		body                   []byte
		status                 int
		code                   codes.Code
	}{
		"missing key":      {"/v1/traces", "", "application/json", fixture, 401, codes.Unauthenticated},
		"unknown key":      {"/v1/traces", "nope", "application/json", fixture, 403, codes.PermissionDenied},
		"long key":         {"/v1/traces", strings.Repeat("k", 200), "application/json", fixture, 403, codes.PermissionDenied},
		"disabled key":     {"/v1/traces", "off", "application/json", fixture, 403, codes.PermissionDenied},
		"bad content type": {"/v1/traces", "good", "text/plain", fixture, 415, codes.InvalidArgument},
		"bad json":         {"/v1/traces", "good", "application/json", []byte("{"), 400, codes.InvalidArgument},
		"too large":        {"/v1/traces", "good", "application/json", bytes.Repeat([]byte(" "), 2<<20), 413, codes.ResourceExhausted},
	} {
		w := h.post(c.path, c.key, c.contentType, c.body)
		var status struct {
			Code    codes.Code `json:"code"`
			Message string     `json:"message"`
		}
		if c.contentType == "application/json" {
			_ = json.Unmarshal(w.Body.Bytes(), &status)
		} else {
			status.Code = c.code
		}
		if w.Code != c.status || status.Code != c.code {
			t.Errorf("%s: status %d, body %s", name, w.Code, w.Body)
		}
	}
	w := h.post("/v1/traces", "nope", "application/x-protobuf", nil)
	var st spb.Status
	if w.Code != 403 || proto.Unmarshal(w.Body.Bytes(), &st) != nil || codes.Code(st.GetCode()) != codes.PermissionDenied {
		t.Errorf("protobuf status: %d %x", w.Code, w.Body)
	}

	h.spans.err = queue.ErrFull
	if w := h.post("/v1/traces", "good", "application/json", fixture); w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "1" {
		t.Errorf("busy: %d, retry after %q", w.Code, w.Header().Get("Retry-After"))
	}
	h.spans.err = nil
	h.queue.err = queue.ErrClosed
	if w := h.post("/v1/traces", "good", "application/json", fixture); w.Code != http.StatusServiceUnavailable {
		t.Errorf("closing: %d", w.Code)
	}
}

func TestMetrics(t *testing.T) {
	h := newHarness(t, 0)
	if w := h.post("/v1/metrics", "good", "application/x-protobuf", []byte{}); w.Code != http.StatusOK {
		t.Errorf("metrics: %d", w.Code)
	}
	if w := h.post("/v1/metrics", "", "application/json", []byte("{}")); w.Code != http.StatusUnauthorized {
		t.Errorf("metrics without a key: %d", w.Code)
	}
}

func TestCORS(t *testing.T) {
	h := newHarness(t, 0)
	r := httptest.NewRequest(http.MethodOptions, "/v1/traces", nil)
	r.Header.Set("Origin", "https://shop.example")
	r.Header.Set("Access-Control-Request-Method", "POST")
	r.Header.Set("Access-Control-Request-Headers", "content-type, x-tracelet-key")
	w := httptest.NewRecorder()
	h.mux.ServeHTTP(w, r)
	if w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Origin") != "*" ||
		!strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), KeyHeader) {
		t.Errorf("preflight: %d %v", w.Code, w.Header())
	}
	if w := h.post("/v1/traces", "good", "application/json", readFixture(t, "node")); w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("export: %v", w.Header())
	}
}

func TestBusy(t *testing.T) {
	h := newHarness(t, 0)
	release, _ := h.gate.Enter(t.Context())
	defer release()
	if w := h.post("/v1/traces", "good", "application/json", readFixture(t, "node")); w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "1" {
		t.Errorf("http: %d %v", w.Code, w.Header())
	}
	_, err := coltracepb.NewTraceServiceClient(dial(t, h)).Export(withKey(t, "good"), request(t, "node"))
	if status.Code(err) != codes.ResourceExhausted {
		t.Errorf("grpc: %v", err)
	}
}
