package digest

import (
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/monitor"
)

func TestCronFailuresBecomeIssues(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	woken := 0
	m := &Monitors{
		Store: e.store, Interval: time.Minute, MaxPerProject: 10,
		Notify: func() { woken++ }, Logger: slog.New(slog.DiscardHandler),
	}
	schedule, _ := monitor.ParseInterval(10, "minute", "UTC")
	checkIn := func(status monitor.Status, env string) {
		t.Helper()
		_, err := m.CheckIn(ctx, e.project.ID, monitor.CheckIn{
			Slug: "sync-invoices", Status: status, Environment: env, Release: "shop@1.4.2",
			TraceID: "dc7bafa3ba74411989851f57d0df166d", Config: &monitor.Config{Schedule: schedule}, Time: e.now,
		}, false)
		if err != nil {
			t.Fatal(err)
		}
	}

	checkIn(monitor.Error, "production")
	checkIn(monitor.OK, "production")
	checkIn(monitor.Error, "staging")
	if woken != 2 {
		t.Errorf("woken %d times", woken)
	}
	// Then production misses its next run.
	e.now = e.now.Add(12 * time.Minute)
	m.DetectOnce(ctx)
	if woken != 3 {
		t.Errorf("woken %d times after detection", woken)
	}
	e.drain(e.digester(e.store))

	issues, err := e.store.Issues(ctx, e.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, i := range issues {
		got = append(got, fmt.Sprintf("%s | %s | %d", i.Title, i.Culprit, i.TimesSeen))
	}
	slices.Sort(got)
	// One issue per monitor and environment, whatever the kind of failure: an error and a
	// missed run in each.
	want := []string{
		"Cron job sync-invoices failed | sync-invoices | 2",
		"Cron job sync-invoices failed | sync-invoices | 2",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("issues = %q, want %q", got, want)
	}
	for _, i := range issues {
		events, _ := e.store.IssueEvents(ctx, i.ID)
		for _, ev := range events {
			if ev.Release != "shop@1.4.2" || ev.Environment == "" {
				t.Errorf("event %+v", ev)
			}
		}
	}
}
