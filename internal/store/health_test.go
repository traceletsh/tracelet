package store_test

import (
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/health"
	"github.com/traceletsh/tracelet/internal/store"
)

func (e *issueEnv) health(reports ...health.Report) {
	e.t.Helper()
	if err := e.s.RecordHealth(e.t.Context(), e.project.ID, reports); err != nil {
		e.t.Fatal(err)
	}
}

func (e *issueEnv) releases(f store.ReleaseFilter) map[string]store.ReleaseHealth {
	e.t.Helper()
	if f.ProjectIDs == nil {
		f.ProjectIDs = []int64{e.project.ID}
	}
	if f.Until.IsZero() {
		f.Since, f.Until = e.clock.now().Add(-24*time.Hour).Truncate(time.Hour), e.clock.now().Add(time.Hour).Truncate(time.Hour)
	}
	f.Limit = 50
	list, err := e.s.ReleaseHealthList(e.t.Context(), f)
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[string]store.ReleaseHealth{}
	for _, r := range list {
		out[r.Version] = r
	}
	return out
}

func TestRecordHealth(t *testing.T) {
	e := newIssueEnv(t)
	now := e.clock.now()
	user := func(id string) string { return health.HashUser(e.project.ID, id) }
	session := func(sid, uid string, o health.Outcome) health.Report {
		return health.Report{Kind: health.Session, Release: "web@2", Environment: "production", Started: now.Add(-10 * time.Minute),
			SessionID: sid, User: user(uid), Outcome: o, Count: 1}
	}
	e.health(session("a", "u1", health.Healthy), session("b", "u1", health.Healthy), session("c", "u2", health.Healthy))
	// Updates move a session to a worse outcome, never back, and never count it twice.
	e.health(session("a", "u1", health.Errored), session("a", "u1", health.Errored))
	e.health(session("b", "u1", health.Unhandled))
	e.health(session("b", "u1", health.Healthy))
	e.health(health.Report{Kind: health.Request, Release: "web@2", Environment: "production", Started: now.Add(-5 * time.Minute), Outcome: health.Healthy, Count: 40},
		health.Report{Kind: health.Request, Release: "web@2", Environment: "production", Started: now.Add(-5 * time.Minute), Outcome: health.Crashed, Count: 2},
		health.Report{Kind: health.Request, Release: "web@2", Environment: "staging", Started: now.Add(-5 * time.Minute), Outcome: health.Errored, Count: 7})
	e.health(session("d", "u3", health.Crashed))
	// Too old, from the future, or without a release: dropped.
	e.health(health.Report{Kind: health.Session, Release: "web@2", Started: now.Add(-6 * 24 * time.Hour), SessionID: "x", Outcome: health.Crashed, Count: 1},
		health.Report{Kind: health.Session, Release: "web@2", Started: now.Add(2 * time.Hour), SessionID: "y", Outcome: health.Crashed, Count: 1},
		health.Report{Kind: health.Session, Started: now, SessionID: "z", Outcome: health.Crashed, Count: 1})

	r := e.releases(store.ReleaseFilter{})["web@2"]
	if want := (store.HealthCounts{1, 1, 0, 1, 1}); r.Sessions != want {
		t.Errorf("sessions = %v, want %v", r.Sessions, want)
	}
	if want := (store.HealthCounts{40, 7, 0, 0, 2}); r.Requests != want {
		t.Errorf("requests = %v, want %v", r.Requests, want)
	}
	if r.Users != 3 || r.FailedUsers != 2 {
		t.Errorf("users = %d, failed %d", r.Users, r.FailedUsers)
	}
	staging := e.releases(store.ReleaseFilter{Environments: []string{"staging"}})["web@2"]
	if staging.Sessions.Total() != 0 || staging.Requests != (store.HealthCounts{0, 7}) || staging.Users != 0 {
		t.Errorf("staging = %+v", staging)
	}

	// A session forgotten after its TTL counts again if it reports.
	if n, err := e.s.PruneHealthSessions(t.Context(), now.Add(time.Minute)); err != nil || n != 4 {
		t.Fatalf("pruned %d: %v", n, err)
	}
	e.health(session("a", "u1", health.Errored))
	if r := e.releases(store.ReleaseFilter{})["web@2"]; r.Sessions.Total() != 5 {
		t.Errorf("after prune = %v", r.Sessions)
	}
}

func TestReleaseHealthList(t *testing.T) {
	e := newIssueEnv(t)
	now := e.clock.now()
	report := func(release string, at time.Time, o health.Outcome, n int64) health.Report {
		return health.Report{Kind: health.Request, Release: release, Environment: "production", Started: at, Outcome: o, Count: n}
	}
	e.health(report("api@1", now.Add(-3*time.Hour), health.Healthy, 10), report("api@1", now.Add(-3*time.Hour), health.Crashed, 1))
	e.clock.advance(time.Minute)
	e.health(report("api@2", now.Add(-time.Hour), health.Healthy, 30), report("api@2", now.Add(-2*time.Hour), health.Errored, 3))

	list, err := e.s.ReleaseHealthList(t.Context(), store.ReleaseFilter{
		ProjectIDs: []int64{e.project.ID}, Since: now.Add(-24 * time.Hour), Until: now.Add(time.Hour), Limit: 10,
	})
	if err != nil || len(list) != 2 || list[0].Version != "api@2" || list[1].Version != "api@1" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if list[1].Requests.Failed() != 1 || list[0].Requests.Total() != 33 {
		t.Errorf("counts = %+v", list)
	}
	series, err := e.s.ReleaseHealthSeries(t.Context(), store.ReleaseFilter{
		ProjectIDs: []int64{e.project.ID}, Version: "api@2", Since: now.Add(-24 * time.Hour), Until: now.Add(time.Hour),
	})
	if err != nil || len(series) != 2 || series[0].Requests != (store.HealthCounts{0, 3}) || series[1].Requests != (store.HealthCounts{30}) {
		t.Errorf("series = %+v, %v", series, err)
	}

	// Release health is kept as long as events.
	e.clock.advance(31 * 24 * time.Hour)
	res, err := e.s.ApplyRetention(t.Context(), 30, 100)
	if err != nil || res.Health != 3 {
		t.Errorf("retention = %+v, %v", res, err)
	}
}
