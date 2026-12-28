package store_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/store"
)

type triage struct {
	*issueEnv
	n int
}

func newTriage(t *testing.T) *triage { return &triage{issueEnv: newIssueEnv(t)} }

func (e *triage) send(hash, release, user string) store.SaveResult {
	e.t.Helper()
	e.n++
	c := e.enqueue(e.project.ID, fmt.Sprint("ev", e.n))
	ev := e.event(c[0], hash, e.clock.now())
	ev.Release, ev.UserKey = release, user
	return e.save(ev)
}

func (e *triage) issue(hash string) store.Issue {
	e.t.Helper()
	var id int64
	err := e.d.Read.QueryRowContext(e.t.Context(), e.d.Rebind(`SELECT issue_id FROM issue_hashes WHERE project_id = ? AND hash = ?`),
		e.project.ID, hash).Scan(&id)
	if err != nil {
		e.t.Fatalf("issue for %s: %v", hash, err)
	}
	i, err := e.s.IssueByID(e.t.Context(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return i
}

func (e *triage) change(hash string, c store.IssueChange) {
	e.t.Helper()
	if n, err := e.s.UpdateIssues(e.t.Context(), e.org.ID, []int64{e.issue(hash).ID}, c); n != 1 || err != nil {
		e.t.Fatalf("change %s: %d, %v", hash, n, err)
	}
}

func TestResolveInNextRelease(t *testing.T) {
	e := newTriage(t)
	e.send("bug", "1.0", "")
	e.clock.advance(time.Second)
	e.send("other", "1.1", "") // 1.1 is out but the fix is not in it
	e.clock.advance(time.Second)
	e.change("bug", store.IssueChange{Status: store.IssueResolved, ResolvedInNextRelease: true})
	if i := e.issue("bug"); !i.ResolvedInNextRelease || i.ResolvedInRelease != "" {
		t.Fatalf("resolved = %+v", i)
	}

	e.clock.advance(time.Second)
	for _, release := range []string{"1.0", "1.1"} {
		if res := e.send("bug", release, ""); res.Regressed != 0 {
			t.Errorf("an event from %s, out before resolving, reopened the issue", release)
		}
	}
	e.clock.advance(time.Second)
	if res := e.send("bug", "1.2", ""); res.Regressed != 1 {
		t.Fatal("an event from a release out after resolving should reopen the issue")
	}
	if i := e.issue("bug"); i.Status != store.IssueUnresolved || i.ResolvedInNextRelease || i.RegressedAt == nil {
		t.Errorf("regressed = %+v", i)
	}

	// Events without a release cannot show they ran old code.
	e.change("bug", store.IssueChange{Status: store.IssueResolved, ResolvedInNextRelease: true})
	e.clock.advance(time.Second)
	if res := e.send("bug", "", ""); res.Regressed != 1 {
		t.Error("an event without a release should reopen the issue")
	}

	// Only resolving takes the next release.
	e.change("bug", store.IssueChange{Status: store.IssueIgnored, ResolvedInNextRelease: true})
	if i := e.issue("bug"); i.ResolvedInNextRelease {
		t.Error("an ignored issue kept the next release")
	}
}

func TestSnooze(t *testing.T) {
	e := newTriage(t)
	ctx := t.Context()

	e.send("events", "", "")
	e.change("events", store.IssueChange{Status: store.IssueIgnored, Snooze: store.Snooze{Events: 2}})
	if i := e.issue("events"); i.SnoozeUntilEvents != 3 {
		t.Fatalf("snooze target = %d, want the 1 event so far + 2", i.SnoozeUntilEvents)
	}
	if res := e.send("events", "", ""); res.Woken != 0 || e.issue("events").Status != store.IssueIgnored {
		t.Error("woke after 1 of 2 events")
	}
	if res := e.send("events", "", ""); res.Woken != 1 {
		t.Fatalf("result = %+v", res)
	}
	if i := e.issue("events"); i.Status != store.IssueUnresolved || i.SnoozeUntilEvents != 0 || i.RegressedAt != nil {
		t.Errorf("woken = %+v", i)
	}

	// Users count only once each.
	e.send("users", "", "a")
	e.change("users", store.IssueChange{Status: store.IssueIgnored, Snooze: store.Snooze{Users: 1}})
	if res := e.send("users", "", "a"); res.Woken != 0 {
		t.Error("a user already counted woke the issue")
	}
	if res := e.send("users", "", "b"); res.Woken != 1 {
		t.Errorf("a new user should wake the issue: %+v", res)
	}

	// A time passes without events.
	e.send("time", "", "")
	e.send("forever", "", "")
	e.change("time", store.IssueChange{Status: store.IssueIgnored, Snooze: store.Snooze{Until: e.clock.now().Add(time.Hour)}})
	e.change("forever", store.IssueChange{Status: store.IssueIgnored})
	if n, err := e.s.WakeSnoozed(ctx); n != 0 || err != nil {
		t.Errorf("woke %d early: %v", n, err)
	}
	e.clock.advance(time.Hour)
	if n, err := e.s.WakeSnoozed(ctx); n != 1 || err != nil {
		t.Fatalf("woke %d: %v", n, err)
	}
	if i := e.issue("time"); i.Status != store.IssueUnresolved || i.SnoozeUntil != nil {
		t.Errorf("woken = %+v", i)
	}
	if i := e.issue("forever"); i.Status != store.IssueIgnored {
		t.Error("an issue ignored without a snooze came back")
	}

	// An event after the time wakes the issue too, even before the waker runs.
	e.change("time", store.IssueChange{Status: store.IssueIgnored, Snooze: store.Snooze{Until: e.clock.now().Add(time.Minute)}})
	e.clock.advance(time.Minute)
	if res := e.send("time", "", ""); res.Woken != 1 {
		t.Errorf("result = %+v", res)
	}

	// Any other status ends the snooze.
	e.change("time", store.IssueChange{Status: store.IssueIgnored, Snooze: store.Snooze{Events: 5, Users: 5}})
	e.change("time", store.IssueChange{Status: store.IssueResolved})
	if i := e.issue("time"); i.SnoozeUntilEvents != 0 || i.SnoozeUntilUsers != 0 {
		t.Errorf("resolved issue kept its snooze: %+v", i)
	}
}

func TestAssignees(t *testing.T) {
	e := newTriage(t)
	ctx := t.Context()
	dev := mustUser(t, e.s, "dev@example.com")
	if err := e.s.AddMember(ctx, e.org.ID, dev.ID, store.RoleMember); err != nil {
		t.Fatal(err)
	}
	e.send("mine", "", "")
	e.send("theirs", "", "")
	e.send("nobody", "", "")
	e.change("mine", store.IssueChange{Assign: true, AssigneeID: e.owner.ID})
	e.change("theirs", store.IssueChange{Assign: true, AssigneeID: dev.ID})

	list := func(f store.IssueFilter) []string {
		t.Helper()
		f.OrganizationID, f.Limit = e.org.ID, 10
		page, err := e.s.ListIssues(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		var titles []string
		for _, i := range page.Issues {
			titles = append(titles, i.Title)
		}
		return titles
	}
	if got := list(store.IssueFilter{AssigneeID: dev.ID}); len(got) != 1 || got[0] != e.issue("theirs").Title {
		t.Errorf("assigned to dev = %v", got)
	}
	if got := list(store.IssueFilter{Unassigned: true}); len(got) != 1 || got[0] != e.issue("nobody").Title {
		t.Errorf("unassigned = %v", got)
	}

	// A status change leaves the assignee alone; unassigning clears it.
	e.change("mine", store.IssueChange{Status: store.IssueResolved})
	if i := e.issue("mine"); i.AssigneeID != e.owner.ID {
		t.Errorf("assignee = %d after resolving", i.AssigneeID)
	}
	e.change("mine", store.IssueChange{Assign: true})
	if i := e.issue("mine"); i.AssigneeID != 0 {
		t.Errorf("assignee = %d after unassigning", i.AssigneeID)
	}

	// Leaving the organization gives up its issues.
	if err := e.s.RemoveMember(ctx, e.org.ID, dev.ID); err != nil {
		t.Fatal(err)
	}
	if i := e.issue("theirs"); i.AssigneeID != 0 {
		t.Errorf("assignee = %d after leaving", i.AssigneeID)
	}
}
