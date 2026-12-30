package sentry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/config"
	"github.com/traceletsh/tracelet/internal/health"
	"github.com/traceletsh/tracelet/internal/ingest"
	"github.com/traceletsh/tracelet/internal/logs"
	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/queue"
	"github.com/traceletsh/tracelet/internal/scrub"
	"github.com/traceletsh/tracelet/internal/store"
)

type fakeKeys struct {
	keys  map[string]store.IngestKey
	err   error
	calls int
}

func (f *fakeKeys) Get(_ context.Context, pk string) (store.IngestKey, bool, error) {
	f.calls++
	if f.err != nil {
		return store.IngestKey{}, false, f.err
	}
	k, ok := f.keys[pk]
	return k, ok, nil
}

type fakeQueue struct {
	mu     sync.Mutex
	events []store.QueuedEvent
	err    error
}

func (q *fakeQueue) Write(_ context.Context, events []store.QueuedEvent) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.err != nil {
		return q.err
	}
	q.events = append(q.events, events...)
	return nil
}

type fakeSpans struct {
	mu    sync.Mutex
	spans []store.Span
	err   error
}

func (f *fakeSpans) Write(_ context.Context, spans []store.Span) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.spans = append(f.spans, spans...)
	return nil
}

type fakeMonitors struct {
	mu       sync.Mutex
	checkIns []monitor.CheckIn
	latest   []bool
	err      error
}

func (f *fakeMonitors) CheckIn(_ context.Context, _ int64, c monitor.CheckIn, latest bool) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", f.err
	}
	f.checkIns = append(f.checkIns, c)
	f.latest = append(f.latest, latest)
	if c.ID == "" {
		return "generated", nil
	}
	return c.ID, nil
}

type fakeLogs struct {
	mu      sync.Mutex
	records []store.Log
	err     error
}

func (f *fakeLogs) Write(_ context.Context, records []store.Log) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.records = append(f.records, records...)
	return nil
}

type fakeHealth struct {
	mu      sync.Mutex
	reports []health.Report
}

func (f *fakeHealth) RecordHealth(_ context.Context, _ int64, reports []health.Report) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reports = append(f.reports, reports...)
	return nil
}

type harness struct {
	keys     *fakeKeys
	queue    *fakeQueue
	spans    *fakeSpans
	monitors *fakeMonitors
	health   *fakeHealth
	records  *fakeLogs
	limiter  *ingest.RateLimiter
	gate     *ingest.Gate
	logs     *bytes.Buffer
	mux      *http.ServeMux
}

var testLimits = config.Ingest{MaxCompressedSize: 1 << 20, MaxDecompressedSize: 4 << 20, MaxEventSize: 64 << 10}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{
		keys: &fakeKeys{keys: map[string]store.IngestKey{
			fixtureKey:      {ID: 1, ProjectID: fixtureProject, Active: true},
			"disabled":      {ID: 2, ProjectID: fixtureProject, Active: false},
			"other":         {ID: 3, ProjectID: 7, Active: true},
			"limited":       {ID: 4, ProjectID: fixtureProject, Active: true, RateLimit: &store.RateLimit{Count: 2, Window: time.Minute}},
			"spans-limited": {ID: 5, ProjectID: fixtureProject, Active: true, SpanRateLimit: &store.RateLimit{Count: 1, Window: time.Minute}},
			"scrubbed":      {ID: 6, ProjectID: fixtureProject, Active: true, Scrub: true},
		}},
		queue:    &fakeQueue{},
		spans:    &fakeSpans{},
		monitors: &fakeMonitors{},
		health:   &fakeHealth{},
		records:  &fakeLogs{},
		limiter:  ingest.NewRateLimiter(),
		gate:     ingest.NewGate(1, 0),
		logs:     &bytes.Buffer{},
		mux:      http.NewServeMux(),
	}
	New(Options{
		Keys:      h.keys,
		Limiter:   h.limiter,
		Queue:     h.queue,
		Spans:     h.spans,
		Monitors:  h.monitors,
		Health:    h.health,
		Logs:      h.records,
		LogLimits: logs.Limits{MaxBodySize: 64, MaxAttributes: 8},
		Limits:    testLimits,
		Gate:      h.gate,
		Logger:    slog.New(slog.NewTextHandler(h.logs, nil)),
	}).Register(h.mux)
	return h
}

func (h *harness) do(r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.mux.ServeHTTP(w, r)
	return w
}

func post(path, key string, body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if key != "" {
		r.Header.Set("X-Sentry-Auth", "Sentry sentry_version=7, sentry_key="+key)
	}
	return r
}

const eventID = "fc6d8c0c43fc4630ad850ee518f1b9d0"

func envelope(items ...string) string {
	return `{"event_id":"` + eventID + `"}` + "\n" + strings.Join(items, "\n")
}

func eventItem(payload string) string { return "{\"type\":\"event\"}\n" + payload }

func decodeBody(t *testing.T, w *httptest.ResponseRecorder) map[string]string {
	t.Helper()
	var out map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("body %q: %v", w.Body, err)
	}
	return out
}

func TestEnvelopeQueuesEvents(t *testing.T) {
	h := newHarness(t)
	w := h.do(post("/api/42/envelope/", fixtureKey, envelope(
		eventItem(`{"event_id":"`+eventID+`","message":"boom"}`),
		"{\"type\":\"attachment\",\"length\":3}\nabc",
		"{\"type\":\"session\"}\n{}",
	)))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	if got := decodeBody(t, w)["id"]; got != eventID {
		t.Errorf("id = %q", got)
	}
	if len(h.queue.events) != 1 {
		t.Fatalf("queued = %+v, want only the event item", h.queue.events)
	}
	e := h.queue.events[0]
	if e.ProjectID != fixtureProject || e.Kind != store.KindSentryEvent || e.EventID != eventID ||
		string(e.Payload) != `{"event_id":"`+eventID+`","message":"boom"}` || e.ReceivedAt.IsZero() {
		t.Errorf("queued event = %+v", e)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("Access-Control-Allow-Origin = %q", got)
	}
}

func TestEnvelopeWithoutEvents(t *testing.T) {
	h := newHarness(t)
	w := h.do(post("/api/42/envelope/", fixtureKey, envelope("{\"type\":\"session\"}\n{}")))
	if w.Code != http.StatusOK || decodeBody(t, w)["id"] != eventID {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	w = h.do(post("/api/42/envelope/", fixtureKey, "{}\n{\"type\":\"client_report\"}\n{}"))
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "{}" {
		t.Fatalf("no event id: status = %d, body %s", w.Code, w.Body)
	}
	if len(h.queue.events) != 0 {
		t.Errorf("queued = %+v", h.queue.events)
	}
}

func TestEnvelopeEventIDs(t *testing.T) {
	const other = "0a1b2c3d4e5f60718293a4b5c6d7e8f9"
	tests := map[string]struct {
		header, payload string
		want            string
	}{
		"from payload":            {`{"event_id":"` + eventID + `"}`, `{"event_id":"` + other + `"}`, other},
		"from header":             {`{"event_id":"` + eventID + `"}`, `{}`, eventID},
		"dashed and upper":        {`{}`, `{"event_id":"0A1B2C3D-4E5F-6071-8293-A4B5C6D7E8F9"}`, other},
		"invalid payload id":      {`{"event_id":"` + eventID + `"}`, `{"event_id":"nope"}`, eventID},
		"payload id not a string": {`{}`, `{"event_id":42}`, ""},
		"generated":               {`{}`, `{}`, ""},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			w := h.do(post("/api/42/envelope/", fixtureKey, tc.header+"\n"+eventItem(tc.payload)))
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, body %s", w.Code, w.Body)
			}
			got := h.queue.events[0].EventID
			if tc.want != "" && got != tc.want {
				t.Errorf("event id = %q, want %q", got, tc.want)
			}
			if _, ok := normalizeEventID(got); !ok {
				t.Errorf("event id %q is not 32 hex digits", got)
			}
			if resp := decodeBody(t, w)["id"]; resp != got {
				t.Errorf("response id = %q, queued %q", resp, got)
			}
		})
	}
}

func TestRoutes(t *testing.T) {
	h := newHarness(t)
	body := envelope(eventItem(`{}`))
	for _, path := range []string{"/api/42/envelope/", "/api/42/envelope", "/api/42/envelope/?sentry_key=x"} {
		if w := h.do(post(path, fixtureKey, body)); w.Code != http.StatusOK {
			t.Errorf("POST %s = %d", path, w.Code)
		}
	}
	for _, path := range []string{"/api/42/store/", "/api/42/store"} {
		if w := h.do(post(path, fixtureKey, `{}`)); w.Code != http.StatusOK {
			t.Errorf("POST %s = %d", path, w.Code)
		}
	}
	// Other methods and paths fall through to whatever else the mux serves.
	for _, r := range []*http.Request{
		httptest.NewRequest(http.MethodGet, "/api/42/envelope/", nil),
		httptest.NewRequest(http.MethodPost, "/api/42/envelope/extra", nil),
		httptest.NewRequest(http.MethodPost, "/api/42/minidump/", nil),
	} {
		if w := h.do(r); w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s = %d", r.Method, r.URL.Path, w.Code)
		}
	}
}

func TestPreflight(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{"/api/42/envelope/", "/api/42/store/"} {
		r := httptest.NewRequest(http.MethodOptions, path, nil)
		r.Header.Set("Origin", "https://shop.example.com")
		r.Header.Set("Access-Control-Request-Method", "POST")
		w := h.do(r)
		if w.Code != http.StatusNoContent {
			t.Fatalf("OPTIONS %s = %d", path, w.Code)
		}
		hdr := w.Header()
		if hdr.Get("Access-Control-Allow-Origin") != "*" ||
			!strings.Contains(hdr.Get("Access-Control-Allow-Methods"), "POST") ||
			!strings.Contains(hdr.Get("Access-Control-Allow-Headers"), "X-Sentry-Auth") ||
			!strings.Contains(hdr.Get("Access-Control-Expose-Headers"), "X-Sentry-Rate-Limits") {
			t.Errorf("OPTIONS %s headers = %v", path, hdr)
		}
	}
	if h.keys.calls != 0 {
		t.Errorf("preflight looked up %d keys", h.keys.calls)
	}
}

func TestAuthentication(t *testing.T) {
	body := envelope(eventItem(`{}`))
	tests := map[string]struct {
		r      func() *http.Request
		status int
	}{
		"missing key": {func() *http.Request { return post("/api/42/envelope/", "", body) }, http.StatusUnauthorized},
		"unknown key": {func() *http.Request { return post("/api/42/envelope/", "nope", body) }, http.StatusForbidden},
		"overlong key": {func() *http.Request {
			return post("/api/42/envelope/", strings.Repeat("a", 65), body)
		}, http.StatusForbidden},
		"disabled key":      {func() *http.Request { return post("/api/42/envelope/", "disabled", body) }, http.StatusForbidden},
		"other project key": {func() *http.Request { return post("/api/42/envelope/", "other", body) }, http.StatusForbidden},
		"non-numeric project": {func() *http.Request {
			return post("/api/abc/envelope/", fixtureKey, body)
		}, http.StatusNotFound},
		"zero project": {func() *http.Request { return post("/api/0/envelope/", fixtureKey, body) }, http.StatusNotFound},
		"query key": {func() *http.Request {
			return post("/api/42/envelope/?sentry_key="+fixtureKey+"&sentry_version=7", "", body)
		}, http.StatusOK},
		"authorization header": {func() *http.Request {
			r := post("/api/42/envelope/", "", body)
			r.Header.Set("Authorization", "Sentry sentry_key="+fixtureKey)
			return r
		}, http.StatusOK},
		"dsn in envelope": {func() *http.Request {
			return post("/api/42/envelope/", "", `{"dsn":"https://`+fixtureKey+`@tracelet.test/42"}`+"\n"+eventItem(`{}`))
		}, http.StatusOK},
		"unknown dsn key": {func() *http.Request {
			return post("/api/42/envelope/", "", `{"dsn":"https://nope@tracelet.test/42"}`+"\n"+eventItem(`{}`))
		}, http.StatusForbidden},
		"store without key": {func() *http.Request { return post("/api/42/store/", "", `{}`) }, http.StatusUnauthorized},
		"store unknown key": {func() *http.Request { return post("/api/42/store/", "nope", `{}`) }, http.StatusForbidden},
		"header key wins over dsn": {func() *http.Request {
			return post("/api/42/envelope/", "disabled", `{"dsn":"https://`+fixtureKey+`@tracelet.test/42"}`+"\n"+eventItem(`{}`))
		}, http.StatusForbidden},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			w := h.do(tc.r())
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d (body %s)", w.Code, tc.status, w.Body)
			}
			if tc.status != http.StatusOK {
				if len(h.queue.events) != 0 {
					t.Errorf("queued %d events", len(h.queue.events))
				}
				if w.Header().Get("X-Sentry-Error") == "" || decodeBody(t, w)["detail"] == "" {
					t.Errorf("error response without a reason: %v %s", w.Header(), w.Body)
				}
				if w.Header().Get("Access-Control-Allow-Origin") != "*" {
					t.Error("error response without CORS headers, browsers would hide it")
				}
			}
		})
	}
}

func TestKeyCheckedBeforeBodyIsRead(t *testing.T) {
	h := newHarness(t)
	r := httptest.NewRequest(http.MethodPost, "/api/42/envelope/", failingReader{})
	r.Header.Set("X-Sentry-Auth", "Sentry sentry_key=nope")
	if w := h.do(r); w.Code != http.StatusForbidden {
		t.Fatalf("status = %d", w.Code)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("body should not be read") }

func TestRejectedPayloads(t *testing.T) {
	big := `{"message":"` + strings.Repeat("x", int(testLimits.MaxEventSize)) + `"}`
	tests := map[string]struct {
		path, body string
		encoding   string
		status     int
	}{
		"malformed envelope":    {"/api/42/envelope/", "not json\n", "", http.StatusBadRequest},
		"event not json":        {"/api/42/envelope/", envelope(eventItem(`nope`)), "", http.StatusBadRequest},
		"event is array":        {"/api/42/envelope/", envelope(eventItem(`[1]`)), "", http.StatusBadRequest},
		"event too large":       {"/api/42/envelope/", envelope(eventItem(big)), "", http.StatusRequestEntityTooLarge},
		"store event not json":  {"/api/42/store/", `nope`, "", http.StatusBadRequest},
		"store event too large": {"/api/42/store/", big, "", http.StatusRequestEntityTooLarge},
		"body too large":        {"/api/42/envelope/", strings.Repeat("x", int(testLimits.MaxCompressedSize)+1), "", http.StatusRequestEntityTooLarge},
		"unknown encoding":      {"/api/42/envelope/", "{}", "zstd", http.StatusUnsupportedMediaType},
		"corrupt gzip":          {"/api/42/envelope/", "{}", "gzip", http.StatusBadRequest},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			r := post(tc.path, fixtureKey, tc.body)
			if tc.encoding != "" {
				r.Header.Set("Content-Encoding", tc.encoding)
			}
			w := h.do(r)
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d (body %.200s)", w.Code, tc.status, w.Body)
			}
			if len(h.queue.events) != 0 {
				t.Errorf("queued %d events", len(h.queue.events))
			}
		})
	}

	t.Run("one bad event rejects the envelope", func(t *testing.T) {
		h := newHarness(t)
		w := h.do(post("/api/42/envelope/", fixtureKey, envelope(eventItem(`{}`), eventItem(`nope`))))
		if w.Code != http.StatusBadRequest || len(h.queue.events) != 0 {
			t.Fatalf("status = %d, queued %d", w.Code, len(h.queue.events))
		}
	})
	t.Run("malformed reason is reported", func(t *testing.T) {
		h := newHarness(t)
		w := h.do(post("/api/42/envelope/", fixtureKey, "{}\n{\"type\":\"attachment\",\"length\":10}\nabc"))
		if got := w.Header().Get("X-Sentry-Error"); !strings.Contains(got, "length 10") {
			t.Errorf("X-Sentry-Error = %q", got)
		}
	})
}

func TestStore(t *testing.T) {
	h := newHarness(t)
	w := h.do(post("/api/42/store/", fixtureKey, `{"event_id":"`+eventID+`","message":"legacy"}`))
	if w.Code != http.StatusOK || decodeBody(t, w)["id"] != eventID {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	if len(h.queue.events) != 1 || h.queue.events[0].EventID != eventID || h.queue.events[0].Kind != store.KindSentryEvent {
		t.Fatalf("queued = %+v", h.queue.events)
	}

	w = h.do(post("/api/42/store/", fixtureKey, `{"message":"no id"}`))
	if id := decodeBody(t, w)["id"]; w.Code != http.StatusOK || len(id) != 32 || id != h.queue.events[1].EventID {
		t.Fatalf("generated id: status = %d, body %s", w.Code, w.Body)
	}
}

func TestRateLimit(t *testing.T) {
	h := newHarness(t)
	now := time.Date(2026, 12, 17, 10, 0, 15, 0, time.UTC)
	h.limiter.SetClock(func() time.Time { return now })

	one := envelope(eventItem(`{}`))
	for i := range 2 {
		if w := h.do(post("/api/42/envelope/", "limited", one)); w.Code != http.StatusOK {
			t.Fatalf("event %d: status = %d", i+1, w.Code)
		}
	}
	w := h.do(post("/api/42/envelope/", "limited", one))
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("over the limit: status = %d", w.Code)
	}
	if got := w.Header().Get("Retry-After"); got != "45" {
		t.Errorf("Retry-After = %q, want the rest of the minute", got)
	}
	if got := w.Header().Get("X-Sentry-Rate-Limits"); got != "45:error:key" {
		t.Errorf("X-Sentry-Rate-Limits = %q", got)
	}
	if len(h.queue.events) != 2 {
		t.Errorf("queued %d events, want 2", len(h.queue.events))
	}

	// Data the limit does not cover is still accepted.
	if w := h.do(post("/api/42/envelope/", "limited", envelope("{\"type\":\"session\"}\n{}"))); w.Code != http.StatusOK {
		t.Errorf("session while limited: status = %d", w.Code)
	}
	if w := h.do(post("/api/42/store/", "limited", `{}`)); w.Code != http.StatusTooManyRequests {
		t.Errorf("store while limited: status = %d", w.Code)
	}
	// Unlimited keys are unaffected.
	if w := h.do(post("/api/42/envelope/", fixtureKey, one)); w.Code != http.StatusOK {
		t.Errorf("unlimited key: status = %d", w.Code)
	}

	now = now.Add(45 * time.Second)
	if w := h.do(post("/api/42/envelope/", "limited", one)); w.Code != http.StatusOK {
		t.Errorf("next window: status = %d", w.Code)
	}
}

func TestQueueErrors(t *testing.T) {
	tests := map[string]struct {
		err        error
		status     int
		retryAfter string
		logged     bool
	}{
		"full":    {queue.ErrFull, http.StatusTooManyRequests, "1", false},
		"closed":  {queue.ErrClosed, http.StatusServiceUnavailable, "1", false},
		"db down": {errors.New("database is locked"), http.StatusServiceUnavailable, "1", true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.queue.err = tc.err
			w := h.do(post("/api/42/envelope/", fixtureKey, envelope(eventItem(`{}`))))
			if w.Code != tc.status || w.Header().Get("Retry-After") != tc.retryAfter {
				t.Fatalf("status = %d, Retry-After %q", w.Code, w.Header().Get("Retry-After"))
			}
			if w.Header().Get("X-Sentry-Rate-Limits") != "" {
				t.Error("server trouble must not look like a key rate limit")
			}
			if logged := strings.Contains(h.logs.String(), "ingest request failed"); logged != tc.logged {
				t.Errorf("logged = %v: %s", logged, h.logs)
			}
		})
	}
}

func TestKeyLookupError(t *testing.T) {
	h := newHarness(t)
	h.keys.err = errors.New("database is down")
	w := h.do(post("/api/42/envelope/", fixtureKey, envelope(eventItem(`{}`))))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "database") {
		t.Errorf("internal error leaked to the client: %s", w.Body)
	}
}

func TestClientGoneIsNotLogged(t *testing.T) {
	h := newHarness(t)
	h.queue.err = context.Canceled
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r := post("/api/42/envelope/", fixtureKey, envelope(eventItem(`{}`))).WithContext(ctx)
	h.do(r)
	if h.logs.Len() != 0 {
		t.Errorf("logged: %s", h.logs)
	}
}

// TestFixtures replays every recorded SDK request and checks that exactly the event items were
// queued, with the IDs the SDK chose.
func TestFixtures(t *testing.T) {
	for _, f := range loadFixtures(t) {
		t.Run(f.Name, func(t *testing.T) {
			h := newHarness(t)
			r := httptest.NewRequest(f.Method, f.Path+queryPart(f.Query), bytes.NewReader(f.Body))
			for k, v := range f.Headers {
				r.Header.Set(k, v)
			}
			w := h.do(r)
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, body %s", w.Code, w.Body)
			}

			var wantIDs []string
			if f.IsEnvelope() {
				env, err := ParseEnvelope(f.Decoded(t))
				if err != nil {
					t.Fatal(err)
				}
				for _, it := range env.Items {
					if it.Type == "event" {
						wantIDs = append(wantIDs, payloadEventID(t, it.Payload))
					}
				}
			} else {
				wantIDs = append(wantIDs, payloadEventID(t, f.Decoded(t)))
			}
			if len(h.queue.events) != len(wantIDs) {
				t.Fatalf("queued %d events, want %d", len(h.queue.events), len(wantIDs))
			}
			for i, e := range h.queue.events {
				if e.EventID != wantIDs[i] || !json.Valid(e.Payload) {
					t.Errorf("event %d: id %q, want %q", i, e.EventID, wantIDs[i])
				}
			}
			if len(wantIDs) > 0 && decodeBody(t, w)["id"] != wantIDs[0] {
				t.Errorf("response = %s", w.Body)
			}
			for _, s := range h.spans.spans {
				if s.ProjectID != fixtureProject || s.ReceivedAt.IsZero() || s.TraceID == "" || s.Source != "sentry" {
					t.Errorf("span = %+v", s)
				}
			}
		})
	}
}

func queryPart(q string) string {
	if q == "" {
		return ""
	}
	return "?" + q
}

func payloadEventID(t *testing.T, payload []byte) string {
	t.Helper()
	var v struct {
		EventID string `json:"event_id"`
	}
	if err := json.Unmarshal(payload, &v); err != nil || v.EventID == "" {
		t.Fatalf("fixture event without event_id: %v", err)
	}
	return v.EventID
}

const (
	traceID = "3c4c70b720d74131bda3bebf9a5a3cd2"
	rootID  = "bf0c9efa8dd36e46"
)

func transactionItem(spans string) string {
	return "{\"type\":\"transaction\"}\n" + `{"type":"transaction","transaction":"POST /orders",` +
		`"start_timestamp":1798576405.0,"timestamp":1798576405.25,"release":"shop@1.4.2",` +
		`"contexts":{"trace":{"trace_id":"` + traceID + `","span_id":"` + rootID + `","op":"http.server"}},` +
		`"spans":[` + spans + `]}`
}

func TestEnvelopeStoresSpans(t *testing.T) {
	h := newHarness(t)
	w := h.do(post("/api/42/envelope/", fixtureKey, envelope(
		eventItem(`{"message":"boom"}`),
		transactionItem(`{"span_id":"8b6cfcaf7292782a","parent_span_id":"`+rootID+`","op":"db","start_timestamp":1798576405.1,"timestamp":1798576405.2}`),
		"{\"type\":\"span\"}\n"+`{"version":2,"items":[{"trace_id":"`+traceID+`","span_id":"ab846bf1d14b50d5","name":"GET /","status":"ok","is_segment":true,"start_timestamp":1798576406,"end_timestamp":1798576407,"attributes":{}}]}`,
	)))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	if len(h.queue.events) != 1 {
		t.Errorf("queued %d events", len(h.queue.events))
	}
	if len(h.spans.spans) != 3 {
		t.Fatalf("stored %d spans, want 3", len(h.spans.spans))
	}
	for _, s := range h.spans.spans {
		if s.ProjectID != fixtureProject || s.TraceID != traceID || s.ReceivedAt.IsZero() {
			t.Errorf("span = %+v", s)
		}
	}
}

func TestBusySpansAskForBackoff(t *testing.T) {
	h := newHarness(t)
	h.spans.err = queue.ErrFull
	w := h.do(post("/api/42/envelope/", fixtureKey, envelope(transactionItem(""))))
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d", w.Code)
	}
	if got := w.Header().Get("X-Sentry-Rate-Limits"); got != "1:transaction;span:organization" {
		t.Errorf("X-Sentry-Rate-Limits = %q", got)
	}
	h.spans.err = queue.ErrClosed
	if w := h.do(post("/api/42/envelope/", fixtureKey, envelope(transactionItem("")))); w.Code != http.StatusServiceUnavailable {
		t.Errorf("status while closing = %d", w.Code)
	}
}

func TestSpansDoNotUseRateLimit(t *testing.T) {
	h := newHarness(t)
	for range 5 {
		if w := h.do(post("/api/42/envelope/", "limited", envelope(transactionItem("")))); w.Code != http.StatusOK {
			t.Fatalf("status = %d", w.Code)
		}
	}
	if len(h.spans.spans) != 5 {
		t.Errorf("stored %d spans", len(h.spans.spans))
	}
}

func TestSpanRateLimit(t *testing.T) {
	h := newHarness(t)
	child := `{"span_id":"8b6cfcaf7292782a","parent_span_id":"` + rootID + `","op":"db","start_timestamp":1798576405.1,"timestamp":1798576405.2}`
	w := h.do(post("/api/42/envelope/", "spans-limited", envelope(eventItem(`{"message":"boom"}`), transactionItem(child))))
	if w.Code != http.StatusOK || len(h.queue.events) != 1 || len(h.spans.spans) != 0 {
		t.Fatalf("status = %d, events %d, spans %d", w.Code, len(h.queue.events), len(h.spans.spans))
	}
	secs, rest, _ := strings.Cut(w.Header().Get("X-Sentry-Rate-Limits"), ":")
	if n, err := strconv.Atoi(secs); err != nil || n < 1 || n > 60 || rest != "transaction;span:key" {
		t.Errorf("X-Sentry-Rate-Limits = %q", w.Header().Get("X-Sentry-Rate-Limits"))
	}
}

func TestScrubsSpans(t *testing.T) {
	child := `{"span_id":"8b6cfcaf7292782a","parent_span_id":"` + rootID + `","op":"db","start_timestamp":1798576405.1,` +
		`"timestamp":1798576405.2,"data":{"db.password":"hunter2","db.system":"postgresql"}}`
	for key, want := range map[string]any{"scrubbed": scrub.Filtered, fixtureKey: "hunter2"} {
		h := newHarness(t)
		if w := h.do(post("/api/42/envelope/", key, envelope(transactionItem(child)))); w.Code != http.StatusOK {
			t.Fatalf("status = %d", w.Code)
		}
		found := false
		for _, sp := range h.spans.spans {
			if sp.SpanID != "8b6cfcaf7292782a" {
				continue
			}
			found = true
			if sp.Attributes["db.password"] != want || sp.Attributes["db.system"] != "postgresql" {
				t.Errorf("%s: attributes = %v", key, sp.Attributes)
			}
		}
		if !found {
			t.Errorf("%s: span not stored", key)
		}
	}
}

// Spans and logs may not take the slots kept for errors; the errors sent with them still are.
func TestTelemetryShareFull(t *testing.T) {
	h := newHarness(t)
	release, ok := h.gate.TryTelemetry()
	if !ok {
		t.Fatal("no telemetry slot")
	}
	defer release()
	w := h.do(post("/api/42/envelope/", fixtureKey, envelope(eventItem(`{"message":"boom"}`), transactionItem(""))))
	if w.Code != http.StatusTooManyRequests || len(h.queue.events) != 1 || len(h.spans.spans) != 0 {
		t.Fatalf("status = %d, events %d, spans %d", w.Code, len(h.queue.events), len(h.spans.spans))
	}
	if got := w.Header().Get("X-Sentry-Rate-Limits"); got != "1:transaction;span;log_item:organization" {
		t.Errorf("X-Sentry-Rate-Limits = %q", got)
	}
}

func TestOversizedTransaction(t *testing.T) {
	h := newHarness(t)
	big := `{"span_id":"8b6cfcaf7292782a","op":"db","description":"` + strings.Repeat("x", int(testLimits.MaxEventSize)) + `","start_timestamp":1798576405.1}`
	if w := h.do(post("/api/42/envelope/", fixtureKey, envelope(transactionItem(big)))); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d", w.Code)
	}
}

func TestBusy(t *testing.T) {
	h := newHarness(t)
	release, _ := h.gate.Enter(t.Context())
	w := h.do(post("/api/42/envelope/", fixtureKey, envelope(eventItem(`{}`))))
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "1" || len(h.queue.events) != 0 {
		t.Fatalf("status = %d, Retry-After %q", w.Code, w.Header().Get("Retry-After"))
	}
	release()
	if w := h.do(post("/api/42/envelope/", fixtureKey, envelope(eventItem(`{}`)))); w.Code != http.StatusOK {
		t.Fatalf("after: %d", w.Code)
	}
}

func TestEnvelopeEventLimit(t *testing.T) {
	h := newHarness(t)
	items := make([]string, maxEnvelopeEvents+1)
	for i := range items {
		items[i] = eventItem(`{}`)
	}
	if w := h.do(post("/api/42/envelope/", fixtureKey, envelope(items...))); w.Code != http.StatusRequestEntityTooLarge || len(h.queue.events) != 0 {
		t.Fatalf("status = %d, queued %d", w.Code, len(h.queue.events))
	}
}
