package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/store"
)

const runA = "41bd885e5f6641ce9c89e3a6138ef729"

func (e *issueEnv) checkIn(slug string, status monitor.Status, id string, config *monitor.Config) store.CheckInResult {
	e.t.Helper()
	res, err := e.s.RecordCheckIn(e.t.Context(), e.project.ID, monitor.CheckIn{
		ID: id, Slug: slug, Status: status, Environment: "production", Release: "jobs@1.0", Config: config, Time: e.clock.now(),
	}, false, 100)
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func (e *issueEnv) queuedFailures() int {
	e.t.Helper()
	claimed, err := e.s.ClaimEvents(e.t.Context(), store.KindEvent, "test", 100, time.Minute)
	if err != nil {
		e.t.Fatal(err)
	}
	return len(claimed)
}

func (e *issueEnv) monitorRow(slug string) store.MonitorRow {
	e.t.Helper()
	rows, err := e.s.ListMonitors(e.t.Context(), store.MonitorFilter{ProjectIDs: []int64{e.project.ID}, Recent: 10})
	if err != nil {
		e.t.Fatal(err)
	}
	for _, r := range rows {
		if r.Monitor.Slug == slug {
			return r
		}
	}
	e.t.Fatalf("no monitor %s in %+v", slug, rows)
	return store.MonitorRow{}
}

func every(n int, unit string) *monitor.Config {
	s, err := monitor.ParseInterval(n, unit, "UTC")
	if err != nil {
		panic(err)
	}
	return &monitor.Config{Schedule: s}
}

func TestRecordCheckIn(t *testing.T) {
	e := newIssueEnv(t)
	start := e.clock.now()

	res := e.checkIn("nightly", monitor.InProgress, runA, every(10, "minute"))
	if res.ID != runA || res.Queued {
		t.Fatalf("start = %+v", res)
	}
	e.clock.advance(3 * time.Second)
	e.checkIn("nightly", monitor.OK, runA, nil)

	r := e.monitorRow("nightly")
	if r.State != monitor.Healthy || r.Environment != "production" || r.Monitor.Schedule == nil {
		t.Fatalf("row = %+v", r)
	}
	if want := start.Add(10 * time.Minute).UnixMilli(); r.NextExpect.Int64 != want {
		t.Errorf("next expected %d, want %d", r.NextExpect.Int64, want)
	}
	if len(r.Recent) != 1 || r.Recent[0].Status != monitor.OK || r.Recent[0].DurationMS.Int64 != 3000 || r.Recent[0].Release != "jobs@1.0" {
		t.Errorf("runs = %+v", r.Recent)
	}

	// Some SDKs send a run's end before its start; the start must not reopen it.
	e.checkIn("cleanup", monitor.Error, runA, nil)
	e.checkIn("cleanup", monitor.InProgress, runA, nil)
	c := e.monitorRow("cleanup")
	if c.State != monitor.Failing || len(c.Recent) != 1 || c.Recent[0].Status != monitor.Error || c.Monitor.Schedule != nil {
		t.Errorf("cleanup = %+v", c)
	}
	if n := e.queuedFailures(); n != 1 {
		t.Errorf("queued %d failures", n)
	}

	// A heartbeat reports a finished run with no ID.
	if res := e.checkIn("heartbeat", monitor.OK, "", nil); len(res.ID) != 32 {
		t.Errorf("heartbeat id %q", res.ID)
	}
}

func TestCheckInLatestAndLimit(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	latest := monitor.CheckIn{Slug: "job", Status: monitor.OK, Environment: "production", Time: e.clock.now()}
	if _, err := e.s.RecordCheckIn(ctx, e.project.ID, latest, true, 100); !errors.Is(err, store.ErrNoRun) {
		t.Errorf("latest without a run: %v", err)
	}
	e.checkIn("job", monitor.InProgress, runA, nil)
	res, err := e.s.RecordCheckIn(ctx, e.project.ID, latest, true, 100)
	if err != nil || res.ID != runA {
		t.Errorf("latest = %+v, %v", res, err)
	}
	if r := e.monitorRow("job"); r.Recent[0].Status != monitor.OK {
		t.Errorf("run = %+v", r.Recent[0])
	}

	other := monitor.CheckIn{Slug: "another", Status: monitor.OK, Environment: "production", Time: e.clock.now()}
	if _, err := e.s.RecordCheckIn(ctx, e.project.ID, other, false, 1); !errors.Is(err, store.ErrMonitorLimit) {
		t.Errorf("past the cap: %v", err)
	}
}

func TestDetectFailures(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	e.checkIn("sync", monitor.OK, "", every(10, "minute"))

	// Due at +10 minutes with a minute of margin: not missed yet at +10.
	e.clock.advance(10 * time.Minute)
	if res, err := e.s.DetectFailures(ctx, 100); err != nil || res.Missed != 0 {
		t.Fatalf("early: %+v, %v", res, err)
	}
	e.clock.advance(2 * time.Minute)
	res, err := e.s.DetectFailures(ctx, 100)
	if err != nil || res.Missed != 1 || !res.Queued {
		t.Fatalf("missed: %+v, %v", res, err)
	}
	if res, _ := e.s.DetectFailures(ctx, 100); res.Missed != 0 {
		t.Errorf("counted twice: %+v", res)
	}
	r := e.monitorRow("sync")
	if r.State != monitor.Failing || r.Recent[0].Status != monitor.Missed || !r.Recent[0].ExpectedAt.Valid {
		t.Errorf("after missing: %+v", r)
	}
	if n := e.queuedFailures(); n != 1 {
		t.Errorf("queued %d", n)
	}

	// A run that never finishes times out after the default 30 minutes.
	e.checkIn("sync", monitor.InProgress, runA, nil)
	e.clock.advance(31 * time.Minute)
	res, err = e.s.DetectFailures(ctx, 100)
	if err != nil || res.TimedOut != 1 {
		t.Fatalf("timeout: %+v, %v", res, err)
	}
	// Its late end changes nothing.
	e.checkIn("sync", monitor.OK, runA, nil)
	// The next run was missed too while this one kept going.
	runs, _ := e.s.MonitorRuns(ctx, r.Monitor.ID, "production", 0, 10)
	if len(runs) != 4 || runs[0].Status != monitor.Missed || runs[1].CheckInID != runA ||
		runs[1].Status != monitor.Timeout || runs[1].DurationMS.Int64 != (30*time.Minute).Milliseconds() {
		t.Errorf("runs = %+v", runs)
	}

	// Muted monitors still record failures but raise no issue.
	m := r.Monitor
	m.Muted = true
	if err := e.s.UpdateMonitor(ctx, m); err != nil {
		t.Fatal(err)
	}
	e.queuedFailures()
	e.clock.advance(time.Hour)
	res, _ = e.s.DetectFailures(ctx, 100)
	if res.Missed != 1 || res.Queued {
		t.Errorf("muted: %+v", res)
	}
}

func TestMonitorRunsPaging(t *testing.T) {
	e := newIssueEnv(t)
	for range 5 {
		e.checkIn("job", monitor.OK, "", nil)
		e.clock.advance(time.Minute)
	}
	id := e.monitorRow("job").Monitor.ID
	first, err := e.s.MonitorRuns(t.Context(), id, "production", 0, 3)
	if err != nil || len(first) != 3 {
		t.Fatalf("first page %d: %v", len(first), err)
	}
	rest, _ := e.s.MonitorRuns(t.Context(), id, "production", 3, 3)
	if len(rest) != 2 || rest[0].StartedAt >= first[2].StartedAt {
		t.Errorf("second page %+v", rest)
	}
	if n, err := e.s.CountMonitorRuns(t.Context(), id, "production"); err != nil || n != 5 {
		t.Errorf("count %d: %v", n, err)
	}
}

func TestMonitorEditAndRetention(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	e.checkIn("job", monitor.OK, "", every(1, "hour"))
	m, envs, err := e.s.GetMonitor(ctx, []int64{e.project.ID}, e.monitorRow("job").Monitor.ID)
	if err != nil || len(envs) != 1 {
		t.Fatalf("get: %+v, %v", envs, err)
	}
	if _, _, err := e.s.GetMonitor(ctx, []int64{e.project.ID + 1000}, m.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("other project: %v", err)
	}

	// Dropping the schedule means nothing is expected any more.
	m.Schedule, m.Name = nil, "Hourly job"
	if err := e.s.UpdateMonitor(ctx, m); err != nil {
		t.Fatal(err)
	}
	if r := e.monitorRow("job"); r.Monitor.Name != "Hourly job" || r.NextExpect.Valid {
		t.Errorf("edited = %+v", r)
	}

	e.clock.advance(11 * 24 * time.Hour)
	res, err := e.s.ApplyRetention(ctx, 10, 100)
	if err != nil || res.CheckIns != 1 {
		t.Errorf("retention = %+v, %v", res, err)
	}
	if err := e.s.DeleteMonitor(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.s.DeleteMonitor(ctx, m.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
}

func TestCheckInNamesMonitor(t *testing.T) {
	e := newIssueEnv(t)
	c := monitor.CheckIn{Slug: "send-weekly-report", Name: "Send weekly report", Status: monitor.OK, Environment: "production", Time: e.clock.now()}
	if _, err := e.s.RecordCheckIn(t.Context(), e.project.ID, c, false, 100); err != nil {
		t.Fatal(err)
	}
	if r := e.monitorRow("send-weekly-report"); r.Monitor.Name != "Send weekly report" {
		t.Errorf("name = %q", r.Monitor.Name)
	}
}
