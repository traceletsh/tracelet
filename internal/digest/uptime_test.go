package digest

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/store"
	"github.com/traceletsh/tracelet/internal/uptime"
)

// scriptedChecker answers each request with the next result it was given.
type scriptedChecker struct {
	mu      sync.Mutex
	results []uptime.Result
	calls   int
}

func (s *scriptedChecker) Run(context.Context, uptime.Check) uptime.Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	r := s.results[0]
	if len(s.results) > 1 {
		s.results = s.results[1:]
	}
	return r
}

func (e *env) issue(title string) store.Issue {
	e.t.Helper()
	issues, err := e.store.Issues(e.t.Context(), e.project.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, i := range issues {
		if i.Title == title {
			return i
		}
	}
	e.t.Fatalf("no issue %q in %+v", title, issues)
	return store.Issue{}
}

func (e *env) deliveries() []store.AlertReason {
	e.t.Helper()
	ds, err := e.store.ClaimDeliveries(e.t.Context(), "test", 10, time.Minute)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []store.AlertReason
	for _, d := range ds {
		out = append(out, d.Reason)
		if err := e.store.FinishDelivery(e.t.Context(), d.ID, store.DeliverySent, ""); err != nil {
			e.t.Fatal(err)
		}
	}
	return out
}

func TestUptimeDownAndRecovered(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	ch, err := e.store.CreateAlertChannel(ctx, e.project.OrganizationID, "slack", store.ChannelSlack, "https://hooks.slack.com/services/x")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.CreateAlertRule(ctx, store.AlertRule{
		OrganizationID: e.project.OrganizationID, Name: "all", OnNewIssue: true, OnRegression: true, Enabled: true, ChannelIDs: []int64{ch.ID},
	}); err != nil {
		t.Fatal(err)
	}
	c := uptime.New(e.project.ID, "https://shop.example.com/health", e.now)
	c.Name = "Shop"
	if err := e.store.CreateUptimeCheck(ctx, &c, 0); err != nil {
		t.Fatal(err)
	}

	down := uptime.Result{StatusCode: 503, Reason: uptime.ReasonStatus, Detail: "Responded 503; expected 200-299."}
	up := uptime.Result{OK: true, StatusCode: 200}
	checker := &scriptedChecker{}
	var woken, alerted int
	u := &Uptime{
		Store: e.store, Checker: checker, Workers: 1, PollInterval: time.Hour, CertWarning: 14 * 24 * time.Hour,
		Notify: func() { woken++ }, AlertsQueued: func() { alerted++ }, Logger: slog.New(slog.DiscardHandler),
	}
	run := func(results ...uptime.Result) {
		t.Helper()
		for _, r := range results {
			r.At = e.now
			checker.results = []uptime.Result{r}
			u.check(ctx, c)
			e.now = e.now.Add(time.Minute)
		}
		e.drain(e.digester(e.store))
	}

	run(down)
	if woken != 0 {
		t.Fatal("one failure under the threshold raised an issue")
	}
	run(down, down)
	issue := e.issue("Shop is down")
	if issue.TimesSeen != 2 || issue.Status != store.IssueUnresolved || issue.Level != string(event.LevelError) || woken != 2 {
		t.Fatalf("down issue = %+v, woken %d", issue, woken)
	}
	if got := e.deliveries(); len(got) != 1 || got[0] != store.AlertNewIssue {
		t.Fatalf("down alerts = %v", got)
	}

	run(up)
	if issue := e.issue("Shop is down"); issue.Status != store.IssueResolved || alerted != 1 {
		t.Fatalf("recovered issue = %+v, alerted %d", issue, alerted)
	}
	if got := e.deliveries(); len(got) != 1 || got[0] != store.AlertRecovered {
		t.Fatalf("recovery alerts = %v", got)
	}

	run(down, down)
	if issue := e.issue("Shop is down"); issue.Status != store.IssueUnresolved || issue.TimesSeen != 3 {
		t.Fatalf("down again = %+v", issue)
	}
	if got := e.deliveries(); len(got) != 1 || got[0] != store.AlertRegression {
		t.Fatalf("down again alerts = %v", got)
	}

	soon := up
	soon.CertExpiresAt = e.now.Add(10 * 24 * time.Hour)
	run(soon, soon)
	cert := e.issue("The certificate of shop.example.com expires soon")
	if cert.TimesSeen != 1 || cert.Level != string(event.LevelWarning) {
		t.Fatalf("certificate issue = %+v", cert)
	}
	renewed := up
	renewed.CertExpiresAt = e.now.Add(90 * 24 * time.Hour)
	run(renewed)
	if cert := e.issue("The certificate of shop.example.com expires soon"); cert.Status != store.IssueResolved {
		t.Fatalf("renewed certificate issue = %+v", cert)
	}
}

func TestUptimeRunRequestsDueChecks(t *testing.T) {
	e := newEnv(t)
	c := uptime.New(e.project.ID, "https://shop.example.com/", e.now)
	c.Name = "Shop"
	if err := e.store.CreateUptimeCheck(t.Context(), &c, 0); err != nil {
		t.Fatal(err)
	}
	checker := &scriptedChecker{results: []uptime.Result{{OK: true, StatusCode: 200, At: e.now}}}
	u := &Uptime{Store: e.store, Checker: checker, Workers: 2, PollInterval: 10 * time.Millisecond, Logger: slog.New(slog.DiscardHandler)}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		u.Run(ctx)
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		rows, err := e.store.ListUptimeChecks(t.Context(), store.UptimeFilter{ProjectIDs: []int64{e.project.ID}})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) == 1 && rows[0].State.LastCheckedAt.Valid {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the check never ran")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	checker.mu.Lock()
	defer checker.mu.Unlock()
	if checker.calls != 1 {
		t.Errorf("requested %d times; the next run is a minute away", checker.calls)
	}
}
