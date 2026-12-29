package sentry

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/db"
	"github.com/traceletsh/tracelet/internal/db/dbtest"
	"github.com/traceletsh/tracelet/internal/ingest"
	"github.com/traceletsh/tracelet/internal/queue"
	"github.com/traceletsh/tracelet/internal/store"
)

type e2e struct {
	db      *db.DB
	store   *store.Store
	keys    *ingest.KeyCache
	writer  *queue.Writer[store.QueuedEvent]
	spans   *queue.Writer[store.Span]
	srv     *httptest.Server
	project store.Project
	key     store.ProjectKey
}

func newE2E(t *testing.T) *e2e {
	t.Helper()
	d := dbtest.Open(t)
	st := store.New(d)
	ctx := t.Context()
	u, err := st.CreateUser(ctx, store.NewUser{Email: "owner@example.com", Name: "Owner", PasswordHash: "x"})
	if err != nil {
		t.Fatal(err)
	}
	org, err := st.CreateOrganization(ctx, "Acme", u.ID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.CreateProject(ctx, org.ID, "Shop", "python")
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := st.ProjectKeys(ctx, p.ID)
	// Fixtures carry the recorded key in headers, query strings and envelope DSNs alike.
	_, err = d.Write.ExecContext(ctx, d.Rebind(`UPDATE project_keys SET public_key = ? WHERE id = ?`), fixtureKey, keys[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	keys[0].PublicKey = fixtureKey

	e := &e2e{db: d, store: st, project: p, key: keys[0]}
	e.keys = ingest.NewKeyCache(st.IngestKey, time.Minute)
	e.writer = queue.NewWriter(st.EnqueueEvents, queue.Options{
		Window:        5 * time.Millisecond,
		BatchSize:     100,
		Buffer:        100,
		CommitTimeout: 5 * time.Second,
		Logger:        slog.New(slog.DiscardHandler),
	})
	e.spans = queue.NewWriter(st.InsertSpans, queue.Options{
		Window: 5 * time.Millisecond, BatchSize: 1000, Buffer: 100, CommitTimeout: 5 * time.Second,
		Logger: slog.New(slog.DiscardHandler),
	})
	mux := http.NewServeMux()
	New(Options{
		Keys:    e.keys,
		Limiter: ingest.NewRateLimiter(),
		Queue:   e.writer,
		Spans:   e.spans,
		Limits:  testLimits,
		Logger:  slog.New(slog.DiscardHandler),
	}).Register(mux)
	e.srv = httptest.NewServer(mux)
	t.Cleanup(func() {
		e.srv.Close()
		e.writer.Close()
		e.spans.Close()
	})
	return e
}

// replay sends a recorded fixture to this test's project.
func (e *e2e) replay(t *testing.T, f fixture) (int, http.Header) {
	t.Helper()
	path := strings.Replace(f.Path, "/42/", "/"+strconv.FormatInt(e.project.ID, 10)+"/", 1)
	req, err := http.NewRequest(f.Method, e.srv.URL+path+queryPart(f.Query), bytes.NewReader(f.Body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range f.Headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode, resp.Header
}

func (e *e2e) queuedIDs(t *testing.T) []string {
	t.Helper()
	rows, err := e.db.Read.QueryContext(t.Context(),
		e.db.Rebind(`SELECT kind, event_id FROM ingest_queue WHERE project_id = ? ORDER BY id`), e.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var kind, id string
		if err := rows.Scan(&kind, &id); err != nil {
			t.Fatal(err)
		}
		if kind != store.KindSentryEvent {
			t.Fatalf("queued kind %q, want %q", kind, store.KindSentryEvent)
		}
		ids = append(ids, id)
	}
	return ids
}

func TestEndToEndFixtures(t *testing.T) {
	e := newE2E(t)
	wantEvents, wantSpans := 0, 0
	for _, f := range loadFixtures(t) {
		status, header := e.replay(t, f)
		if status != http.StatusOK {
			t.Fatalf("%s: status %d (%s)", f.Name, status, header.Get("X-Sentry-Error"))
		}
		if !f.IsEnvelope() {
			wantEvents++
			continue
		}
		env, _ := ParseEnvelope(f.Decoded(t))
		for _, it := range env.Items {
			switch it.Type {
			case "event":
				wantEvents++
			case "span":
				wantSpans += len(spanItems(it.Payload, defaultMaxSpans))
			case "transaction":
				wantSpans += len(transaction(it.Payload, defaultMaxSpans))
			}
		}
	}
	var spans int
	if err := e.db.Read.QueryRowContext(t.Context(), e.db.Rebind(`SELECT COUNT(*) FROM spans WHERE project_id = ?`), e.project.ID).Scan(&spans); err != nil {
		t.Fatal(err)
	}
	if wantSpans == 0 || spans != wantSpans {
		t.Errorf("stored %d spans, want %d", spans, wantSpans)
	}
	ids := e.queuedIDs(t)
	if len(ids) != wantEvents {
		t.Fatalf("queued %d events, want %d", len(ids), wantEvents)
	}
	p, err := e.store.ProjectBySlug(t.Context(), e.project.OrganizationID, e.project.Slug)
	if err != nil {
		t.Fatal(err)
	}
	if p.ReceivedEvents != int64(wantEvents) || p.FirstEventAt == nil || p.LastEventAt == nil {
		t.Errorf("project stats = %d, %v, %v", p.ReceivedEvents, p.FirstEventAt, p.LastEventAt)
	}
}

func TestEndToEndDisabledKeyTakesEffectAtOnce(t *testing.T) {
	e := newE2E(t)
	f := firstEventFixture(t)
	if status, _ := e.replay(t, f); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}

	e.key.Active = false
	if err := e.store.UpdateProjectKey(t.Context(), e.key); err != nil {
		t.Fatal(err)
	}
	// What the API calls after every key change.
	e.keys.Invalidate()
	if status, _ := e.replay(t, f); status != http.StatusForbidden {
		t.Fatalf("disabled key: status %d", status)
	}
	if n := len(e.queuedIDs(t)); n != 1 {
		t.Errorf("queued %d events, want 1", n)
	}
}

func TestEndToEndRateLimit(t *testing.T) {
	e := newE2E(t)
	e.key.RateLimit = &store.RateLimit{Count: 1, Window: time.Hour}
	if err := e.store.UpdateProjectKey(t.Context(), e.key); err != nil {
		t.Fatal(err)
	}
	f := firstEventFixture(t)
	if status, _ := e.replay(t, f); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	status, header := e.replay(t, f)
	if status != http.StatusTooManyRequests || !strings.HasSuffix(header.Get("X-Sentry-Rate-Limits"), ":error:key") {
		t.Fatalf("over the limit: status %d, headers %v", status, header)
	}
}

func TestEndToEndDeletedProject(t *testing.T) {
	e := newE2E(t)
	if err := e.store.DeleteProject(t.Context(), e.project.ID); err != nil {
		t.Fatal(err)
	}
	e.keys.Invalidate()
	if status, _ := e.replay(t, firstEventFixture(t)); status != http.StatusForbidden {
		t.Fatalf("status %d", status)
	}
}

func firstEventFixture(t *testing.T) fixture {
	t.Helper()
	for _, f := range loadFixtures(t) {
		if !f.IsEnvelope() {
			continue
		}
		env, _ := ParseEnvelope(f.Decoded(t))
		if len(env.Items) > 0 && env.Items[0].Type == "event" {
			return f
		}
	}
	t.Fatal("no fixture starts with an event")
	return fixture{}
}
