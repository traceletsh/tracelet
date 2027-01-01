package digest

import (
	"bytes"
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/config"
	"github.com/traceletsh/tracelet/internal/db"
	"github.com/traceletsh/tracelet/internal/db/dbtest"
	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/golden"
	"github.com/traceletsh/tracelet/internal/ingest"
	"github.com/traceletsh/tracelet/internal/ingest/sentry"
	"github.com/traceletsh/tracelet/internal/ingest/sentry/sentrytest"
	"github.com/traceletsh/tracelet/internal/queue"
	"github.com/traceletsh/tracelet/internal/scrub"
	"github.com/traceletsh/tracelet/internal/span"
	"github.com/traceletsh/tracelet/internal/store"
)

var testConfig = config.Processing{
	Workers:         1,
	BatchSize:       100,
	PollInterval:    time.Hour,
	Lease:           time.Minute,
	MaxAttempts:     3,
	RetryDelay:      10 * time.Second,
	FailedRetention: time.Hour,
	MaxClockSkew:    time.Minute,
	MaxEventAge:     30 * 24 * time.Hour,
}

type env struct {
	t       *testing.T
	db      *db.DB
	store   *store.Store
	project store.Project
	now     time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	d := dbtest.Open(t)
	st := store.New(d)
	e := &env{t: t, db: d, store: st, now: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)}
	st.SetClock(func() time.Time { return e.now })
	ctx := t.Context()
	u, err := st.CreateUser(ctx, store.NewUser{Email: "owner@example.com", Name: "Owner", PasswordHash: "x"})
	if err != nil {
		t.Fatal(err)
	}
	org, err := st.CreateOrganization(ctx, "Acme", u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if e.project, err = st.CreateProject(ctx, org.ID, "Shop", "python"); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) digester(s Store) *Digester {
	d := New(Options{
		Store:    s,
		Decoders: map[string]Decoder{store.KindSentryEvent: sentry.Normalize, store.KindEvent: event.FromQueue},
		Config:   testConfig,
		Logger:   slog.New(slog.DiscardHandler),
	})
	d.now = func() time.Time { return e.now }
	return d
}

func (e *env) enqueue(payloads ...string) {
	e.t.Helper()
	var events []store.QueuedEvent
	for i, p := range payloads {
		events = append(events, store.QueuedEvent{
			ProjectID: e.project.ID, Kind: store.KindSentryEvent, EventID: fmt.Sprintf("%032x", i+1),
			Payload: []byte(p), ReceivedAt: e.now,
		})
	}
	if err := e.store.EnqueueEvents(e.t.Context(), events); err != nil {
		e.t.Fatal(err)
	}
}

// drain processes until the queue has nothing ready.
func (e *env) drain(d *Digester) {
	e.t.Helper()
	for range 100 {
		n, err := d.ProcessOnce(e.t.Context())
		if err != nil {
			e.t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
	e.t.Fatal("queue did not drain")
}

func (e *env) queued() int {
	e.t.Helper()
	var n int
	if err := e.db.Read.QueryRowContext(e.t.Context(), `SELECT count(*) FROM ingest_queue`).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) hashes() string {
	e.t.Helper()
	rows, err := e.db.Read.QueryContext(e.t.Context(), e.db.Rebind(`
		SELECT h.hash, i.title, i.culprit FROM issue_hashes h JOIN issues i ON i.id = h.issue_id
		WHERE h.project_id = ?`), e.project.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var hash, title, culprit string
		if err := rows.Scan(&hash, &title, &culprit); err != nil {
			e.t.Fatal(err)
		}
		lines = append(lines, hash+" | "+title+" | "+culprit)
	}
	if err := rows.Err(); err != nil {
		e.t.Fatal(err)
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n") + "\n"
}

// TestFixturesBecomeIssues sends every recorded SDK request through the HTTP handler and the
// queue, then lets the digester turn them into issues.
func TestFixturesBecomeIssues(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	keys, _ := e.store.ProjectKeys(ctx, e.project.ID)
	_, err := e.db.Write.ExecContext(ctx, e.db.Rebind(`UPDATE project_keys SET public_key = ? WHERE id = ?`), sentrytest.Key, keys[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	writer := queue.NewWriter(e.store.EnqueueEvents, queue.Options{
		Window: time.Millisecond, BatchSize: 100, Buffer: 100, CommitTimeout: 5 * time.Second, Logger: slog.New(slog.DiscardHandler),
	})
	defer writer.Close()
	mux := http.NewServeMux()
	sentry.New(sentry.Options{
		Keys:    ingest.NewKeyCache(e.store.IngestKey, time.Minute),
		Limiter: ingest.NewRateLimiter(),
		Queue:   writer,
		Limits:  config.Ingest{MaxCompressedSize: 1 << 20, MaxDecompressedSize: 1 << 22, MaxEventSize: 1 << 20},
		Logger:  slog.New(slog.DiscardHandler),
	}).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, f := range sentrytest.Load(t) {
		path := strings.Replace(f.Path, "/"+strconv.Itoa(sentrytest.Project)+"/", "/"+strconv.FormatInt(e.project.ID, 10)+"/", 1)
		if f.Query != "" {
			path += "?" + f.Query
		}
		req, _ := http.NewRequest(f.Method, srv.URL+path, bytes.NewReader(f.Body))
		for k, v := range f.Headers {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d", f.Name, resp.StatusCode)
		}
	}

	// The handler stamped the rows with the real time.
	e.now = time.Now()
	e.drain(e.digester(e.store))
	if n := e.queued(); n != 0 {
		t.Fatalf("%d events left in the queue", n)
	}
	issues, err := e.store.Issues(ctx, e.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, i := range issues {
		got = append(got, fmt.Sprintf("%s | %s | %d", i.Title, i.Culprit, i.TimesSeen))
	}
	slices.Sort(got)
	want := []string{
		"*errors.errorString: cart is empty | main in main | 1",
		"*errors.errorString: order not found | main in loadOrder | 1",
		// The same text from Go and from the Python SDK 1.x, both without a stack: one issue.
		"Payment provider responded slowly |  | 2",
		// Python 3.x attached the stack: grouped by where it was logged.
		"Payment provider responded slowly | __main__ in <module> | 1",
		// Node's synthetic exception: grouped by its frames, named by the message.
		"Payment provider responded slowly | node_sdk in main | 1",
		"TypeError: Cannot read properties of undefined (reading 'reduce') | node_sdk in checkout | 1",
		"ValueError: Invalid coupon code | __main__ in <module> | 1",
		// The same error from the Python SDK 3.x (envelope) and 1.x (store endpoint): one issue.
		"ZeroDivisionError: division by zero | __main__ in checkout | 2",
		"runtime.plainError: assignment to entry in nil map | main in func2 | 1",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("issues:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// A changed hash splits existing issues on upgrade, even with the same titles.
	golden.Check(t, "testdata/grouping.golden", e.hashes())

	for _, i := range issues {
		events, err := e.store.IssueEvents(ctx, i.ID)
		if err != nil || int64(len(events)) != i.TimesSeen {
			t.Fatalf("%s: %d events stored, %v", i.Title, len(events), err)
		}
		if i.UsersSeen != 1 || i.FirstRelease != "shop@1.4.2" || i.Status != store.IssueUnresolved {
			t.Errorf("%s: %+v", i.Title, i)
		}
		for _, stored := range events {
			ev, err := event.Decode(stored.Payload)
			if err != nil || ev.EventID != stored.EventID || ev.ProjectID != e.project.ID {
				t.Fatalf("stored event = %+v, %v", ev, err)
			}
			if stored.Environment != "production" || stored.Release != "shop@1.4.2" {
				t.Errorf("event %s: environment %q release %q", stored.EventID, stored.Environment, stored.Release)
			}
			// Every frame is classified once stored.
			for _, x := range ev.Exceptions {
				for _, f := range x.Stacktrace.Frames {
					if f.InApp == nil {
						t.Errorf("frame %+v has no in_app", f)
					}
				}
			}
		}
	}
}

func TestUnreadableEventsAreSetAside(t *testing.T) {
	e := newEnv(t)
	e.enqueue(`{"message":"fine"}`, `not json`, `[1,2]`)
	e.drain(e.digester(e.store))
	issues, _ := e.store.Issues(t.Context(), e.project.ID)
	failed, _ := e.store.FailedEvents(t.Context(), e.project.ID)
	if len(issues) != 1 || len(failed) != 2 || e.queued() != 0 {
		t.Fatalf("issues %d, failed %+v, queued %d", len(issues), failed, e.queued())
	}
	if failed[0].Attempts != 1 || !strings.Contains(failed[0].LastError, "not a JSON object") {
		t.Errorf("failed = %+v", failed[0])
	}
}

func TestPanickingEventIsSetAside(t *testing.T) {
	e := newEnv(t)
	d := e.digester(e.store)
	d.Decoders[store.KindSentryEvent] = func(payload []byte, projectID int64, received time.Time) (*event.Event, error) {
		if string(payload) == `{"message":"boom"}` {
			panic("parser bug")
		}
		return sentry.Normalize(payload, projectID, received)
	}
	e.enqueue(`{"message":"fine"}`, `{"message":"boom"}`)
	e.drain(d)
	issues, _ := e.store.Issues(t.Context(), e.project.ID)
	failed, _ := e.store.FailedEvents(t.Context(), e.project.ID)
	if len(issues) != 1 || len(failed) != 1 || !strings.Contains(failed[0].LastError, "panic: parser bug") {
		t.Fatalf("issues %d, failed %+v", len(issues), failed)
	}
}

func TestEventClaimedTooOftenIsSetAside(t *testing.T) {
	e := newEnv(t)
	e.enqueue(`{"message":"crashes its worker"}`)
	if _, err := e.db.Write.ExecContext(t.Context(), e.db.Rebind(`UPDATE ingest_queue SET attempts = ?`), testConfig.MaxAttempts); err != nil {
		t.Fatal(err)
	}
	e.drain(e.digester(e.store))
	issues, _ := e.store.Issues(t.Context(), e.project.ID)
	failed, _ := e.store.FailedEvents(t.Context(), e.project.ID)
	if len(issues) != 0 || len(failed) != 1 || !strings.Contains(failed[0].LastError, "gave up") {
		t.Fatalf("issues %d, failed %+v", len(issues), failed)
	}
}

// flakyStore fails SaveEvents with err, or a plain error, while fail returns true for the batch.
type flakyStore struct {
	*store.Store
	mu    sync.Mutex
	calls int
	fail  func(batch []store.NewEvent) bool
	err   error
}

func (f *flakyStore) SaveEvents(ctx context.Context, batch []store.NewEvent) (store.SaveResult, error) {
	f.mu.Lock()
	f.calls++
	fail := f.fail(batch)
	f.mu.Unlock()
	if fail && f.err != nil {
		return store.SaveResult{}, f.err
	}
	if fail {
		return store.SaveResult{}, errors.New("database unavailable")
	}
	return f.Store.SaveEvents(ctx, batch)
}

func TestRetriesWithBackoffThenSetsAside(t *testing.T) {
	e := newEnv(t)
	flaky := &flakyStore{Store: e.store, fail: func([]store.NewEvent) bool { return true }}
	d := e.digester(flaky)
	e.enqueue(`{"message":"x"}`)

	// Each failure waits twice as long as the one before.
	for attempt, delay := range []time.Duration{10 * time.Second, 20 * time.Second} {
		if n, _ := d.ProcessOnce(t.Context()); n != 1 {
			t.Fatalf("attempt %d claimed %d", attempt+1, n)
		}
		e.now = e.now.Add(delay - time.Millisecond)
		if n, _ := d.ProcessOnce(t.Context()); n != 0 {
			t.Fatalf("retried after %v, before its delay of %v", delay-time.Millisecond, delay)
		}
		e.now = e.now.Add(time.Millisecond)
	}
	if n, _ := d.ProcessOnce(t.Context()); n != 1 {
		t.Fatal("third attempt did not run")
	}
	failed, _ := e.store.FailedEvents(t.Context(), e.project.ID)
	if len(failed) != 1 || failed[0].Attempts != testConfig.MaxAttempts || failed[0].LastError != "database unavailable" || e.queued() != 0 {
		t.Fatalf("after %d attempts: failed %+v, queued %d", testConfig.MaxAttempts, failed, e.queued())
	}

	// A failure that clears up: the event is saved on its next attempt.
	healed := false
	flaky.fail = func([]store.NewEvent) bool { return !healed }
	e.enqueue(`{"message":"y"}`)
	if n, _ := d.ProcessOnce(t.Context()); n != 1 {
		t.Fatal("not claimed")
	}
	healed = true
	e.now = e.now.Add(testConfig.RetryDelay)
	e.drain(d)
	if issues, _ := e.store.Issues(t.Context(), e.project.ID); len(issues) != 1 {
		t.Fatalf("issues = %+v", issues)
	}
}

func TestOutageDoesNotUseUpAttempts(t *testing.T) {
	e := newEnv(t)
	down := true
	flaky := &flakyStore{Store: e.store, err: fmt.Errorf("save: %w", driver.ErrBadConn),
		fail: func([]store.NewEvent) bool { return down }}
	d := e.digester(flaky)
	e.enqueue(`{"message":"a"}`, `{"message":"b"}`)
	for range 2 * testConfig.MaxAttempts {
		if n, err := d.ProcessOnce(t.Context()); n != 2 || err != nil {
			t.Fatalf("claimed %d, err %v", n, err)
		}
		e.now = e.now.Add(testConfig.RetryDelay)
	}
	// The batch is not split into one save per event while the database is down.
	if flaky.calls != 2*testConfig.MaxAttempts {
		t.Errorf("SaveEvents calls = %d", flaky.calls)
	}
	if failed, _ := e.store.FailedEvents(t.Context(), e.project.ID); len(failed) != 0 {
		t.Fatalf("set aside during an outage: %+v", failed)
	}
	down = false
	e.drain(d)
	if issues, _ := e.store.Issues(t.Context(), e.project.ID); len(issues) != 2 || e.queued() != 0 {
		t.Fatalf("issues %d, queued %d after the outage", len(issues), e.queued())
	}
}

func TestWrongClocksUseReceiveTime(t *testing.T) {
	e := newEnv(t)
	e.enqueue(
		`{"message":"from 1970","timestamp":1}`,
		`{"message":"from the future","timestamp":"2030-01-01T00:00:00Z"}`,
		`{"message":"a week late","timestamp":"2026-12-11T12:00:00Z"}`,
	)
	e.drain(e.digester(e.store))
	issues, _ := e.store.Issues(t.Context(), e.project.ID)
	want := map[string]time.Time{
		"from 1970":       e.now,
		"from the future": e.now,
		"a week late":     time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC),
	}
	if len(issues) != len(want) {
		t.Fatalf("issues = %d", len(issues))
	}
	for _, i := range issues {
		if !i.LastSeenAt.Equal(want[i.Title]) {
			t.Errorf("%q last seen %v, want %v", i.Title, i.LastSeenAt, want[i.Title])
		}
	}
}

func TestAlertsWakeTheSender(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	ch, err := e.store.CreateAlertChannel(ctx, e.project.OrganizationID, "slack", store.ChannelSlack, "https://hooks.slack.com/services/x")
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.store.CreateAlertRule(ctx, store.AlertRule{OrganizationID: e.project.OrganizationID, Name: "all", OnNewIssue: true, Enabled: true, ChannelIDs: []int64{ch.ID}})
	if err != nil {
		t.Fatal(err)
	}
	woken := 0
	d := e.digester(e.store)
	d.AlertsQueued = func() { woken++ }

	e.enqueue(`{"message":"first"}`, `{"message":"second"}`)
	e.drain(d)
	if woken != 1 {
		t.Fatalf("woken %d times for one batch", woken)
	}
	e.enqueue(`{"message":"first"}`)
	e.drain(d)
	if woken != 1 {
		t.Fatal("an event of a known issue woke the sender")
	}
	if ds, _ := e.store.ClaimDeliveries(ctx, "test", 10, time.Minute); len(ds) != 2 {
		t.Fatalf("queued %d alerts", len(ds))
	}
}

func TestOneBadEventDoesNotHoldBackItsBatch(t *testing.T) {
	e := newEnv(t)
	poison := fmt.Sprintf("%032x", 2)
	flaky := &flakyStore{Store: e.store, fail: func(batch []store.NewEvent) bool {
		return slices.ContainsFunc(batch, func(ev store.NewEvent) bool { return ev.EventID == poison })
	}}
	e.enqueue(`{"message":"a"}`, `{"message":"poison"}`, `{"message":"c"}`)
	// A failed save that is scheduled for retry is handled, not an error.
	if n, err := e.digester(flaky).ProcessOnce(t.Context()); n != 3 || err != nil {
		t.Fatalf("claimed %d, err %v", n, err)
	}
	issues, _ := e.store.Issues(t.Context(), e.project.ID)
	if len(issues) != 2 || e.queued() != 1 {
		t.Fatalf("issues %d, queued %d; the good events should be saved and only the bad one retried", len(issues), e.queued())
	}
	// One failed batch, then one save per event.
	if flaky.calls != 4 {
		t.Errorf("SaveEvents calls = %d", flaky.calls)
	}
}

func TestRunWakesOnNotifyAndStops(t *testing.T) {
	e := newEnv(t)
	e.now = time.Now()
	d := e.digester(e.store)
	// Run's first pass takes this one, so Run is then waiting out the hour-long poll interval.
	e.enqueue(`{"message":"first pass"}`)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		d.Run(ctx)
		close(done)
	}()

	drained := func() bool {
		deadline := time.Now().Add(5 * time.Second)
		for e.queued() != 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		return e.queued() == 0
	}
	if !drained() {
		t.Fatal("Run did not process the queue on start")
	}
	e.enqueue(`{"message":"wake up"}`)
	d.Notify()
	d.Notify() // never blocks
	if !drained() {
		t.Fatal("Notify did not wake the worker")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
}

type countingCleaner struct{ runs int }

func (c *countingCleaner) Clean(context.Context) error {
	c.runs++
	return nil
}

func TestJanitor(t *testing.T) {
	e := newEnv(t)
	e.enqueue(`{"message":"old"}`, `junk`)
	e.drain(e.digester(e.store))

	err := e.store.InsertSpans(t.Context(), []store.Span{{ProjectID: e.project.ID, ReceivedAt: e.now, Span: span.Span{
		TraceID: "3c4c70b720d74131bda3bebf9a5a3cd2", SpanID: "bf0c9efa8dd36e46", Name: "GET /", Kind: span.KindServer,
		Status: span.StatusOK, Start: e.now, Source: span.SourceSentry,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	traceSpans := func() int {
		spans, err := e.store.TraceSpans(t.Context(), []int64{e.project.ID}, "3c4c70b720d74131bda3bebf9a5a3cd2", 10)
		if err != nil {
			t.Fatal(err)
		}
		return len(spans)
	}

	sourceMaps := &countingCleaner{}
	j := &Janitor{
		Store:              e.store,
		Traces:             e.store,
		Logs:               e.store,
		Retention:          config.Retention{Interval: time.Hour},
		Errors:             config.Errors{RetentionDays: 1, MaxEventsPerIssue: 100},
		TraceRetentionDays: 1,
		FailedRetention:    time.Hour,
		SourceMaps:         sourceMaps,
		Logger:             slog.New(slog.DiscardHandler),
		now:                func() time.Time { return e.now },
	}
	j.RunOnce(t.Context())
	if sourceMaps.runs != 1 {
		t.Fatalf("source map cleanup ran %d times", sourceMaps.runs)
	}
	if issues, _ := e.store.Issues(t.Context(), e.project.ID); len(issues) != 1 || traceSpans() != 1 {
		t.Fatal("nothing has expired yet")
	}
	e.now = e.now.Add(25 * time.Hour)
	j.RunOnce(t.Context())
	issues, _ := e.store.Issues(t.Context(), e.project.ID)
	failed, _ := e.store.FailedEvents(t.Context(), e.project.ID)
	if len(issues) != 0 || len(failed) != 0 || traceSpans() != 0 {
		t.Fatalf("issues %d, failed %d, spans %d after expiry", len(issues), len(failed), traceSpans())
	}
}

type fakeResolver struct {
	failures int
	calls    int
	err      error
}

func (r *fakeResolver) ResolveEvent(_ context.Context, e *event.Event) error {
	r.calls++
	if r.calls <= r.failures {
		e.Message = "kept as it came in"
		if r.err != nil {
			return r.err
		}
		return errors.New("storage unavailable")
	}
	e.Message = "resolved"
	return nil
}

func TestResolvesBeforeGrouping(t *testing.T) {
	e := newEnv(t)
	r := &fakeResolver{failures: 1}
	d := e.digester(e.store)
	d.Resolver = r
	e.enqueue(`{"message":"minified"}`)

	if n, err := d.ProcessOnce(t.Context()); n != 1 || err != nil {
		t.Fatalf("claimed %d, %v", n, err)
	}
	if issues, _ := e.store.Issues(t.Context(), e.project.ID); len(issues) != 0 || e.queued() != 1 {
		t.Fatalf("saved while uploads could not be read: %+v", issues)
	}
	e.now = e.now.Add(testConfig.RetryDelay)
	e.drain(d)
	if issues, _ := e.store.Issues(t.Context(), e.project.ID); len(issues) != 1 || issues[0].Title != "resolved" {
		t.Fatalf("issues = %+v", issues)
	}
}

// Once out of attempts, an event is kept as the resolver left it rather than set aside.
func TestSourceMapOutageDoesNotUseUpAttempts(t *testing.T) {
	e := newEnv(t)
	d := e.digester(e.store)
	d.Resolver = &fakeResolver{failures: 2 * testConfig.MaxAttempts, err: fmt.Errorf("read uploads: %w", driver.ErrBadConn)}
	e.enqueue(`{"message":"minified"}`)
	for range 2 * testConfig.MaxAttempts {
		if n, err := d.ProcessOnce(t.Context()); n != 1 || err != nil {
			t.Fatalf("claimed %d, err %v", n, err)
		}
		e.now = e.now.Add(testConfig.RetryDelay)
	}
	if issues, _ := e.store.Issues(t.Context(), e.project.ID); len(issues) != 0 || e.queued() != 1 {
		t.Fatalf("issues %+v, queued %d during the outage", issues, e.queued())
	}
	e.drain(d)
	issues, _ := e.store.Issues(t.Context(), e.project.ID)
	if len(issues) != 1 || issues[0].Title != "resolved" {
		t.Fatalf("issues %+v after the outage", issues)
	}
}

func TestKeepsEventsSourceMapsCannotResolve(t *testing.T) {
	e := newEnv(t)
	d := e.digester(e.store)
	d.Resolver = &fakeResolver{failures: testConfig.MaxAttempts}
	e.enqueue(`{"message":"minified"}`)
	for range testConfig.MaxAttempts {
		if _, err := d.ProcessOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		e.now = e.now.Add(time.Hour)
	}
	failed, _ := e.store.FailedEvents(t.Context(), e.project.ID)
	issues, _ := e.store.Issues(t.Context(), e.project.ID)
	if len(failed) != 0 || len(issues) != 1 || issues[0].Title != "kept as it came in" {
		t.Fatalf("failed %+v, issues %+v", failed, issues)
	}
}

func TestScrubsWhenTheProjectDoes(t *testing.T) {
	for _, on := range []bool{true, false} {
		e := newEnv(t)
		if err := e.store.SetProjectScrubbing(t.Context(), e.project.ID, on); err != nil {
			t.Fatal(err)
		}
		e.enqueue(`{"message":"login failed","extra":{"password":"hunter2"}}`)
		e.drain(e.digester(e.store))
		issues, _ := e.store.Issues(t.Context(), e.project.ID)
		events, err := e.store.IssueEvents(t.Context(), issues[0].ID)
		if err != nil || len(events) != 1 {
			t.Fatalf("events = %d, %v", len(events), err)
		}
		ev, err := event.Decode(events[0].Payload)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := ev.Extra["password"], map[bool]any{true: scrub.Filtered, false: "hunter2"}[on]; got != want {
			t.Errorf("scrubbing %v: password = %v, want %v", on, got, want)
		}
	}
}
