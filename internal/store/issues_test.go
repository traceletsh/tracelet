package store_test

import (
	"cmp"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/db"
	"github.com/traceletsh/tracelet/internal/db/dbtest"
	"github.com/traceletsh/tracelet/internal/store"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type issueEnv struct {
	t       *testing.T
	d       *db.DB
	s       *store.Store
	clock   *clock
	owner   store.User
	org     store.Organization
	project store.Project
}

func newIssueEnv(t *testing.T) *issueEnv {
	t.Helper()
	d := dbtest.Open(t)
	s := store.New(d)
	c := &clock{t: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)}
	s.SetClock(c.now)
	owner := mustUser(t, s, "owner@example.com")
	org, err := s.CreateOrganization(t.Context(), "Acme", owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.CreateProject(t.Context(), org.ID, "Shop", "python")
	if err != nil {
		t.Fatal(err)
	}
	return &issueEnv{t: t, d: d, s: s, clock: c, owner: owner, org: org, project: p}
}

// enqueue queues events and returns them claimed, as the digest worker sees them.
func (e *issueEnv) enqueue(projectID int64, ids ...string) []store.ClaimedEvent {
	e.t.Helper()
	var queued []store.QueuedEvent
	for _, id := range ids {
		queued = append(queued, store.QueuedEvent{ProjectID: projectID, Kind: store.KindSentryEvent, EventID: id, Payload: []byte(`{}`), ReceivedAt: e.clock.now()})
	}
	if err := e.s.EnqueueEvents(e.t.Context(), queued); err != nil {
		e.t.Fatal(err)
	}
	claimed, err := e.s.ClaimEvents(e.t.Context(), store.KindSentryEvent, "test", 1000, time.Minute)
	if err != nil || len(claimed) != len(ids) {
		e.t.Fatalf("claimed %d of %d: %v", len(claimed), len(ids), err)
	}
	return claimed
}

func (e *issueEnv) event(c store.ClaimedEvent, hash string, at time.Time) store.NewEvent {
	return store.NewEvent{
		QueueID: c.ID, ProjectID: c.ProjectID, EventID: c.EventID, Hash: hash, GroupingVersion: 1,
		Type: "error", Title: "Error " + c.EventID, Culprit: "app in " + c.EventID, Metadata: `{"type":"Error"}`,
		Level: "error", Platform: "python", Timestamp: at, ReceivedAt: c.ReceivedAt, Payload: []byte("payload-" + c.EventID),
	}
}

func (e *issueEnv) save(events ...store.NewEvent) store.SaveResult {
	e.t.Helper()
	res, err := e.s.SaveEvents(e.t.Context(), events)
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func (e *issueEnv) issues() []store.Issue {
	e.t.Helper()
	issues, err := e.s.Issues(e.t.Context(), e.project.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return issues
}

func (e *issueEnv) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.d.Read.QueryRowContext(e.t.Context(), e.d.Rebind(query), args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestClaimEvents(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	var queued []store.QueuedEvent
	for i := range 3 {
		queued = append(queued, store.QueuedEvent{ProjectID: e.project.ID, Kind: store.KindSentryEvent, EventID: fmt.Sprint(i), Payload: []byte(`{}`), ReceivedAt: e.clock.now()})
	}
	queued = append(queued, store.QueuedEvent{ProjectID: e.project.ID, Kind: "other.kind", EventID: "x", Payload: []byte(`{}`), ReceivedAt: e.clock.now()})
	if err := e.s.EnqueueEvents(ctx, queued); err != nil {
		t.Fatal(err)
	}

	first, err := e.s.ClaimEvents(ctx, store.KindSentryEvent, "a", 2, time.Minute)
	if err != nil || len(first) != 2 || first[0].EventID != "0" || first[1].EventID != "1" || first[0].Attempts != 1 ||
		string(first[0].Payload) != `{}` || first[0].Kind != store.KindSentryEvent || !first[0].ReceivedAt.Equal(e.clock.now()) {
		t.Fatalf("first claim = %+v, %v", first, err)
	}
	second, _ := e.s.ClaimEvents(ctx, store.KindSentryEvent, "b", 10, time.Minute)
	if len(second) != 1 || second[0].EventID != "2" {
		t.Fatalf("second claim = %+v; claimed rows must not be handed out twice", second)
	}
	if none, _ := e.s.ClaimEvents(ctx, store.KindSentryEvent, "b", 10, time.Minute); len(none) != 0 {
		t.Fatalf("third claim = %+v", none)
	}
	if other, _ := e.s.ClaimEvents(ctx, "other.kind", "b", 10, time.Minute); len(other) != 1 || other[0].EventID != "x" {
		t.Fatalf("other kind = %+v", other)
	}

	// A worker that died: its rows come back once the lease ends.
	e.clock.advance(time.Minute + time.Millisecond)
	again, _ := e.s.ClaimEvents(ctx, store.KindSentryEvent, "c", 10, time.Minute)
	if len(again) != 3 || again[0].Attempts != 2 {
		t.Fatalf("after the lease = %+v", again)
	}
}

func TestRetryAndFailEvents(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	claimed := e.enqueue(e.project.ID, "a", "b")

	if err := e.s.RetryEvent(ctx, claimed[0].ID, e.clock.now().Add(30*time.Second), "db down"); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.s.ClaimEvents(ctx, store.KindSentryEvent, "w", 10, time.Minute); len(got) != 0 {
		t.Fatalf("retried too early: %+v", got)
	}
	e.clock.advance(30 * time.Second)
	got, _ := e.s.ClaimEvents(ctx, store.KindSentryEvent, "w", 10, time.Minute)
	if len(got) != 1 || got[0].EventID != "a" || got[0].Attempts != 2 {
		t.Fatalf("retry = %+v", got)
	}
	if n := e.count(`SELECT count(*) FROM ingest_queue WHERE last_error = 'db down'`); n != 1 {
		t.Errorf("last_error kept on %d rows", n)
	}

	if err := e.s.FailEvent(ctx, claimed[1].ID, "bad payload"); err != nil {
		t.Fatal(err)
	}
	failed, err := e.s.FailedEvents(ctx, e.project.ID)
	if err != nil || len(failed) != 1 || failed[0].EventID != "b" || failed[0].LastError != "bad payload" ||
		failed[0].Attempts != 1 || string(failed[0].Payload) != `{}` || !failed[0].FailedAt.Equal(e.clock.now()) {
		t.Fatalf("failed = %+v, %v", failed, err)
	}
	if n := e.count(`SELECT count(*) FROM ingest_queue WHERE event_id = 'b'`); n != 0 {
		t.Error("a failed event must leave the queue")
	}

	if n, err := e.s.PurgeFailedEvents(ctx, e.clock.now()); err != nil || n != 0 {
		t.Fatalf("purged %d too early, %v", n, err)
	}
	e.clock.advance(time.Millisecond)
	if n, err := e.s.PurgeFailedEvents(ctx, e.clock.now()); err != nil || n != 1 {
		t.Fatalf("purged %d, %v", n, err)
	}
}

func TestSaveEvents(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	t0 := e.clock.now().Add(-2 * time.Hour)
	c := e.enqueue(e.project.ID, "e1", "e2", "e3", "e4")

	first := e.event(c[0], "hash-a", t0)
	first.Release, first.Environment, first.UserKey, first.TraceID = "1.0", "production", "id:1", "trace-1"
	second := e.event(c[1], "hash-a", t0.Add(90*time.Minute))
	second.Release, second.Environment, second.UserKey = "1.1", "production", "id:2"
	third := e.event(c[2], "hash-a", t0.Add(time.Minute))
	third.UserKey = "id:1"
	other := e.event(c[3], "hash-b", t0.Add(time.Hour))
	other.Environment = "staging"

	res := e.save(first, second, third, other)
	if res != (store.SaveResult{Saved: 4, NewIssues: 2}) {
		t.Fatalf("result = %+v", res)
	}
	issues := e.issues()
	if len(issues) != 2 {
		t.Fatalf("issues = %+v", issues)
	}
	a, b := issues[0], issues[1]
	if a.TimesSeen != 3 || a.UsersSeen != 2 || a.Number != 1 || b.Number != 2 || b.TimesSeen != 1 || b.UsersSeen != 0 {
		t.Errorf("counts: a %+v, b %+v", a, b)
	}
	if !a.FirstSeenAt.Equal(t0) || !a.LastSeenAt.Equal(second.Timestamp) || a.Status != store.IssueUnresolved {
		t.Errorf("seen: %v - %v", a.FirstSeenAt, a.LastSeenAt)
	}
	// The newest event names the issue; the first release is where it began.
	if a.Title != "Error e2" || a.Culprit != "app in e2" || a.FirstRelease != "1.0" || a.LastRelease != "1.1" || a.GroupingVersion != 1 {
		t.Errorf("issue a = %+v", a)
	}
	events, err := e.s.IssueEvents(ctx, a.ID)
	if err != nil || len(events) != 3 {
		t.Fatalf("events = %+v, %v", events, err)
	}
	stored, err := e.s.EventByID(ctx, e.project.ID, "e1")
	if err != nil || stored.IssueID != a.ID || stored.Release != "1.0" || stored.Environment != "production" ||
		stored.TraceID != "trace-1" || string(stored.Payload) != "payload-e1" || !stored.Timestamp.Equal(t0) {
		t.Errorf("stored = %+v, %v", stored, err)
	}
	hourly, err := e.s.IssueHourly(ctx, a.ID)
	if err != nil || len(hourly) != 2 || hourly[0].Count != 2 || hourly[1].Count != 1 || !hourly[0].Hour.Equal(t0.Truncate(time.Hour)) {
		t.Errorf("hourly = %+v, %v", hourly, err)
	}
	if n := e.count(`SELECT count(*) FROM releases WHERE project_id = ?`, e.project.ID); n != 2 {
		t.Errorf("releases = %d", n)
	}
	if n := e.count(`SELECT count(*) FROM environments WHERE project_id = ?`, e.project.ID); n != 2 {
		t.Errorf("environments = %d", n)
	}
	if n := e.count(`SELECT count(*) FROM ingest_queue`); n != 0 {
		t.Errorf("queue rows left: %d", n)
	}

	// The same events again, as after a retry: nothing is counted twice.
	if res := e.save(first, second); res != (store.SaveResult{Duplicates: 2}) {
		t.Errorf("resave = %+v", res)
	}
	// An older event counts but does not rename the issue.
	late := e.enqueue(e.project.ID, "late")
	old := e.event(late[0], "hash-a", t0.Add(-time.Hour))
	old.UserKey = "id:2"
	if res := e.save(old); res != (store.SaveResult{Saved: 1}) {
		t.Errorf("late = %+v", res)
	}
	a, _ = e.s.IssueByID(ctx, a.ID)
	if a.TimesSeen != 4 || a.UsersSeen != 2 || a.Title != "Error e2" || !a.FirstSeenAt.Equal(old.Timestamp) {
		t.Errorf("after a late event: %+v", a)
	}
}

func TestSaveEventsOfDeletedProject(t *testing.T) {
	e := newIssueEnv(t)
	c := e.enqueue(e.project.ID, "a")
	ev := e.event(c[0], "h", e.clock.now())
	if err := e.s.DeleteProject(t.Context(), e.project.ID); err != nil {
		t.Fatal(err)
	}
	if res := e.save(ev); res != (store.SaveResult{Dropped: 1}) {
		t.Fatalf("result = %+v", res)
	}
}

func TestRegressions(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	n := 0
	send := func(hash, release string, at time.Time) store.SaveResult {
		n++
		c := e.enqueue(e.project.ID, fmt.Sprint("ev", n))
		ev := e.event(c[0], hash, at)
		ev.Release = release
		return e.save(ev)
	}
	issue := func(hash string) store.Issue {
		var id int64
		err := e.d.Read.QueryRowContext(ctx, e.d.Rebind(`SELECT issue_id FROM issue_hashes WHERE project_id = ? AND hash = ?`),
			e.project.ID, hash).Scan(&id)
		if err != nil {
			t.Fatalf("issue for %s: %v", hash, err)
		}
		i, err := e.s.IssueByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return i
	}
	now := e.clock.now

	// Plain resolve: only events after the resolution reopen it.
	send("plain", "", now())
	if _, err := e.s.UpdateIssues(ctx, e.org.ID, []int64{issue("plain").ID}, store.IssueChange{Status: store.IssueResolved}); err != nil {
		t.Fatal(err)
	}
	if res := send("plain", "", now().Add(-time.Minute)); res.Regressed != 0 || issue("plain").Status != store.IssueResolved {
		t.Error("an event from before the fix arrived late and reopened the issue")
	}
	e.clock.advance(time.Second)
	if res := send("plain", "", now()); res.Regressed != 1 {
		t.Errorf("result = %+v", res)
	}
	if i := issue("plain"); i.Status != store.IssueUnresolved || i.RegressedAt == nil || i.ResolvedAt != nil {
		t.Errorf("regressed issue = %+v", i)
	}

	// Resolved in a release: old releases do not reopen it, the fixed one and newer do.
	send("rel", "1.0", now())
	if _, err := e.s.UpdateIssues(ctx, e.org.ID, []int64{issue("rel").ID}, store.IssueChange{Status: store.IssueResolved, ResolvedInRelease: "2.0"}); err != nil {
		t.Fatal(err)
	}
	e.clock.advance(time.Second)
	if res := send("rel", "1.0", now()); res.Regressed != 0 {
		t.Error("an event from the old release reopened the issue before the fix shipped")
	}
	e.clock.advance(time.Second)
	send("unrelated", "2.0", now()) // 2.0 is deployed, seen in an earlier batch
	e.clock.advance(time.Second)
	if res := send("rel", "1.0", now()); res.Regressed != 0 {
		t.Error("an event from a release older than the fix reopened the issue")
	}
	e.clock.advance(time.Second)
	if res := send("rel", "2.0", now()); res.Regressed != 1 {
		t.Error("the fix did not work, so the issue should reopen")
	}

	// Events without a release cannot show they ran old code.
	send("norel", "1.0", now())
	if _, err := e.s.UpdateIssues(ctx, e.org.ID, []int64{issue("norel").ID}, store.IssueChange{Status: store.IssueResolved, ResolvedInRelease: "9.0"}); err != nil {
		t.Fatal(err)
	}
	e.clock.advance(time.Second)
	if res := send("norel", "", now()); res.Regressed != 1 {
		t.Errorf("result = %+v", res)
	}

	// Ignored issues stay ignored but keep counting.
	send("ignored", "", now())
	if _, err := e.s.UpdateIssues(ctx, e.org.ID, []int64{issue("ignored").ID}, store.IssueChange{Status: store.IssueIgnored, ResolvedInRelease: "1.0"}); err != nil {
		t.Fatal(err)
	}
	e.clock.advance(time.Second)
	if res := send("ignored", "", now()); res.Regressed != 0 {
		t.Error("an ignored issue reopened")
	}
	if i := issue("ignored"); i.Status != store.IssueIgnored || i.TimesSeen != 2 || i.ResolvedInRelease != "" {
		t.Errorf("ignored = %+v", i)
	}
	if n, err := e.s.UpdateIssues(ctx, e.org.ID, []int64{999999}, store.IssueChange{Status: store.IssueResolved}); n != 0 || err != nil {
		t.Errorf("unknown issue: changed %d, %v", n, err)
	}
}

// Several workers saving batches that share issues, or releases and environments, listed in
// opposite orders, must wait for each other rather than deadlock. The two are tested apart
// because rows locked early in a batch, like a shared release, would serialize the batches and
// hide a wrong order later.
func TestSaveEventsConcurrently(t *testing.T) {
	const workers, batches = 4, 10
	for _, shared := range []string{"issues", "releases"} {
		t.Run(shared, func(t *testing.T) {
			e := newIssueEnv(t)
			claims := make([][]store.ClaimedEvent, workers)
			for w := range workers {
				for b := range batches {
					claims[w] = append(claims[w], e.enqueue(e.project.ID, fmt.Sprint(w, "-", b, "-0"), fmt.Sprint(w, "-", b, "-1"), fmt.Sprint(w, "-", b, "-2"))...)
				}
			}
			errs := make(chan error, workers*batches)
			var wg sync.WaitGroup
			for w := range workers {
				wg.Go(func() {
					names := []string{"a", "b", "c"}
					if w%2 == 1 {
						names = []string{"c", "b", "a"}
					}
					for b := range batches {
						var batch []store.NewEvent
						for i, name := range names {
							claim := claims[w][b*3+i]
							ev := e.event(claim, fmt.Sprint("w", w, "-", name), e.clock.now())
							if shared == "issues" {
								ev.Hash, ev.UserKey = name, fmt.Sprint("u", w)
							} else {
								ev.Release, ev.Environment = name, name
							}
							batch = append(batch, ev)
						}
						_, err := e.s.SaveEvents(t.Context(), batch)
						errs <- err
					}
				})
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				if err != nil {
					t.Fatal(err)
				}
			}
			issues := e.issues()
			if shared == "releases" {
				if len(issues) != 3*workers || e.count(`SELECT count(*) FROM releases`) != 3 {
					t.Fatalf("issues %d, releases %d", len(issues), e.count(`SELECT count(*) FROM releases`))
				}
				return
			}
			if len(issues) != 3 {
				t.Fatalf("issues = %d, want one per hash", len(issues))
			}
			for _, i := range issues {
				if i.TimesSeen != workers*batches || i.UsersSeen != workers {
					t.Errorf("issue %d: times %d users %d", i.Number, i.TimesSeen, i.UsersSeen)
				}
			}
		})
	}
}

// Half the workers create an issue before adding to an existing one and half after, which
// deadlocks if creating an issue takes a lock other than in the batch's lock order.
func TestSaveEventsCreatingIssuesConcurrently(t *testing.T) {
	const workers, batches = 4, 10
	e := newIssueEnv(t)
	e.save(e.event(e.enqueue(e.project.ID, "seed")[0], "m", e.clock.now()))
	claims := make([][]store.ClaimedEvent, workers)
	for w := range workers {
		for b := range batches {
			claims[w] = append(claims[w], e.enqueue(e.project.ID, fmt.Sprint(w, "-", b, "-new"), fmt.Sprint(w, "-", b, "-m"))...)
		}
	}
	errs := make(chan error, workers*batches)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			prefix := "a"
			if w%2 == 1 {
				prefix = "z"
			}
			for b := range batches {
				batch := []store.NewEvent{
					e.event(claims[w][b*2], fmt.Sprint(prefix, w, "-", b), e.clock.now()),
					e.event(claims[w][b*2+1], "m", e.clock.now()),
				}
				_, err := e.s.SaveEvents(t.Context(), batch)
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	issues := e.issues()
	if len(issues) != 1+workers*batches {
		t.Fatalf("issues = %d", len(issues))
	}
	numbers := map[int64]bool{}
	for _, i := range issues {
		numbers[i.Number] = true
	}
	if len(numbers) != len(issues) {
		t.Errorf("issue numbers repeat: %d distinct of %d", len(numbers), len(issues))
	}
}

func TestApplyRetention(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	owner := mustUser(t, e.s, "other@example.com")
	shortOrg, _ := e.s.CreateOrganization(ctx, "Short", owner.ID)
	week := 7
	shortOrg.RetentionDays = &week
	if err := e.s.UpdateOrganization(ctx, shortOrg); err != nil {
		t.Fatal(err)
	}
	shortProject, _ := e.s.CreateProject(ctx, shortOrg.ID, "Short", "go")

	// 30 days ago: kept by the 90-day default, past the short organization's 7 days.
	start := e.clock.now()
	seed := func(projectID int64, prefix string, hashes ...string) {
		for i, h := range hashes {
			c := e.enqueue(projectID, fmt.Sprint(prefix, i))
			e.save(e.event(c[0], h, e.clock.now()))
		}
	}
	seed(e.project.ID, "keep", "k", "k")
	seed(shortProject.ID, "old", "stale", "busy")
	e.clock.advance(30 * 24 * time.Hour)
	seed(shortProject.ID, "new", "busy")
	// Sent late: dated before the cutoff, received now.
	late := e.enqueue(shortProject.ID, "late")
	e.save(e.event(late[0], "late", e.clock.now().Add(-10*24*time.Hour)))

	res, err := e.s.ApplyRetention(ctx, 90, 1000)
	if err != nil {
		t.Fatal(err)
	}
	// The stale issue goes with its event; the busy issue keeps its new event and count, and
	// the late one its only event.
	if res.Issues != 1 || res.Events != 2 {
		t.Errorf("result = %+v", res)
	}
	short, _ := e.s.Issues(ctx, shortProject.ID)
	if len(short) != 2 {
		t.Fatalf("short org issues = %+v", short)
	}
	slices.SortFunc(short, func(a, b store.Issue) int { return cmp.Compare(b.TimesSeen, a.TimesSeen) })
	if short[0].TimesSeen != 2 {
		t.Fatalf("short org issues = %+v", short)
	}
	if events, _ := e.s.IssueEvents(ctx, short[0].ID); len(events) != 1 {
		t.Errorf("busy issue events = %d", len(events))
	}
	if hourly, _ := e.s.IssueHourly(ctx, short[0].ID); len(hourly) != 1 || !hourly[0].Hour.After(start) {
		t.Errorf("hourly = %+v", hourly)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE project_id = ?`, e.project.ID); n != 2 {
		t.Errorf("default org lost events: %d left", n)
	}

	// The per-issue cap keeps the newest events.
	seed(e.project.ID, "more", "k", "k", "k")
	res, err = e.s.ApplyRetention(ctx, 90, 3)
	if err != nil || res.Events != 2 {
		t.Fatalf("cap = %+v, %v", res, err)
	}
	kept := e.issues()[0]
	events, _ := e.s.IssueEvents(ctx, kept.ID)
	if len(events) != 3 || events[0].EventID != "more2" || events[2].EventID != "more0" || kept.TimesSeen != 5 {
		t.Errorf("kept %d events, newest %q, times seen %d", len(events), events[0].EventID, kept.TimesSeen)
	}
}

func TestRetentionInChunks(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	store.SetRetentionChunk(t, 4)
	for i := range 9 {
		c := e.enqueue(e.project.ID, fmt.Sprint("old", i))
		e.save(e.event(c[0], fmt.Sprint("h", i%3), e.clock.now()))
	}
	e.clock.advance(100 * 24 * time.Hour)
	res, err := e.s.ApplyRetention(ctx, 90, 1000)
	if err != nil || res.Events != 9 || res.Issues != 3 {
		t.Fatalf("result = %+v, %v", res, err)
	}
	if n := e.count(`SELECT count(*) FROM issue_hourly`) + e.count(`SELECT count(*) FROM issue_hashes`); n != 0 {
		t.Errorf("%d hourly counts and hashes left", n)
	}

	c := e.enqueue(e.project.ID, "new")
	e.save(e.event(c[0], "h0", e.clock.now()))
	issues := e.issues()
	if len(issues) != 1 || issues[0].TimesSeen != 1 || issues[0].Number != 4 {
		t.Fatalf("issues = %+v", issues)
	}
}

func TestOrganizationRetention(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	days := 30
	e.org.RetentionDays = &days
	if err := e.s.UpdateOrganization(ctx, e.org); err != nil {
		t.Fatal(err)
	}
	m, err := e.s.Membership(ctx, e.org.Slug, e.owner.ID)
	if err != nil || m.RetentionDays == nil || *m.RetentionDays != 30 {
		t.Fatalf("membership = %+v, %v", m, err)
	}
	e.org.RetentionDays = nil
	if err := e.s.UpdateOrganization(ctx, e.org); err != nil {
		t.Fatal(err)
	}
	ms, err := e.s.Memberships(ctx, e.owner.ID)
	if err != nil || len(ms) != 1 || ms[0].RetentionDays != nil {
		t.Fatalf("memberships = %+v, %v", ms, err)
	}
}
