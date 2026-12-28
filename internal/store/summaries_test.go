package store_test

import (
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/store"
)

func TestPlanWeeklySummaries(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	quiet := mustUser(t, e.s, "quiet@example.com")
	if err := e.s.AddMember(ctx, e.org.ID, quiet.ID, store.RoleMember); err != nil {
		t.Fatal(err)
	}
	if on, err := e.s.WeeklySummary(ctx, e.org.ID, quiet.ID); !on || err != nil {
		t.Fatalf("summaries are on by default: %v, %v", on, err)
	}
	if err := e.s.SetWeeklySummary(ctx, e.org.ID, quiet.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := e.s.SetWeeklySummary(ctx, e.org.ID, 9999, false); err == nil {
		t.Error("turned summaries off for someone outside the organization")
	}

	end := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	if n, err := e.s.PlanWeeklySummaries(ctx, end); n != 1 || err != nil {
		t.Fatalf("planned %d: %v", n, err)
	}
	if n, err := e.s.PlanWeeklySummaries(ctx, end); n != 0 || err != nil {
		t.Fatalf("planning again added %d: %v", n, err)
	}
	jobs, err := e.s.ClaimWeeklySummaries(ctx, 10, time.Minute)
	if err != nil || len(jobs) != 1 || jobs[0].UserID != e.owner.ID || !jobs[0].WeekEnd.Equal(end) || jobs[0].Attempts != 1 {
		t.Fatalf("claimed %+v: %v", jobs, err)
	}
	if again, _ := e.s.ClaimWeeklySummaries(ctx, 10, time.Minute); len(again) != 0 {
		t.Fatalf("a leased summary was claimed twice: %+v", again)
	}

	if err := e.s.RetryWeeklySummary(ctx, jobs[0].ID, e.clock.now().Add(time.Minute), "busy"); err != nil {
		t.Fatal(err)
	}
	e.clock.advance(2 * time.Minute)
	jobs, _ = e.s.ClaimWeeklySummaries(ctx, 10, time.Minute)
	if len(jobs) != 1 || jobs[0].Attempts != 2 {
		t.Fatalf("retry = %+v", jobs)
	}
	if err := e.s.FinishWeeklySummary(ctx, jobs[0].ID, store.SummarySent, ""); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.s.PlanWeeklySummaries(ctx, end); n != 0 {
		t.Fatal("a sent summary was planned again")
	}
	if n, err := e.s.PurgeWeeklySummaries(ctx, e.clock.now().Add(time.Second)); n != 1 || err != nil {
		t.Fatalf("purged %d: %v", n, err)
	}
}

func TestWeekStats(t *testing.T) {
	e := newTriage(t)
	ctx := t.Context()
	end := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	start := end.Add(-7 * 24 * time.Hour)

	// The week before: an issue that is fixed, then comes back.
	e.send("old", "", "")
	e.send("old", "", "")
	e.change("old", store.IssueChange{Status: store.IssueResolved})

	e.clock.set(start.Add(25 * time.Hour)) // the second day of the week
	e.send("old", "", "")
	e.send("fixed", "", "")
	e.clock.set(start.Add(49 * time.Hour))
	for range 3 {
		e.send("new", "", "")
	}
	e.change("fixed", store.IssueChange{Status: store.IssueResolved})
	e.change("new", store.IssueChange{Assign: true, AssigneeID: e.owner.ID})
	for range 9 {
		e.send("muted", "", "")
	}
	e.change("muted", store.IssueChange{Status: store.IssueIgnored})
	e.clock.set(end.Add(time.Hour))
	e.send("new", "", "") // after the week

	projects, err := e.s.SummaryProjects(ctx, e.org.ID, e.owner.ID)
	if err != nil || len(projects) != 1 {
		t.Fatalf("projects = %+v, %v", projects, err)
	}
	w, err := e.s.WeekStats(ctx, projects, end)
	if err != nil {
		t.Fatal(err)
	}
	if w.Events != 14 || w.PrevEvents != 2 || w.NewIssues != 3 || w.Regressions != 1 || w.Resolved != 1 || w.Quiet() {
		t.Errorf("stats = %+v", w)
	}
	if len(w.Projects) != 1 || w.Projects[0].Events != 14 || w.Projects[0].NewIssues != 3 {
		t.Errorf("projects = %+v", w.Projects)
	}
	if w.OpenTotal != 2 || len(w.Open) != 2 || w.Open[0].ID != e.issue("new").ID || !w.Open[0].New ||
		w.Open[1].ID != e.issue("old").ID || !w.Open[1].Regressed || w.Open[1].New {
		t.Errorf("open = %+v", w.Open)
	}
	// The ignored issue is busiest, but whoever muted it does not want to hear about it.
	if len(w.Top) != 3 || w.Top[0].Events != 3 || w.Top[0].Daily != [7]int64{0, 0, 3, 0, 0, 0, 0} {
		t.Errorf("top = %+v", w.Top)
	}

	assigned, total, err := e.s.AssignedIssues(ctx, projects, e.owner.ID, end)
	if err != nil || total != 1 || len(assigned) != 1 || assigned[0].Events != 3 || assigned[0].Project.Slug != "shop" {
		t.Errorf("assigned = %+v, %d, %v", assigned, total, err)
	}

	before, err := e.s.WeekStats(ctx, projects, start.Add(-7*24*time.Hour))
	if err != nil || !before.Quiet() || len(before.Top) != 0 {
		t.Errorf("a week with nothing in it = %+v, %v", before, err)
	}
}
