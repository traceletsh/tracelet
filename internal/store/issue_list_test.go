package store_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/store"
)

func titles(issues []store.Issue) []string {
	out := make([]string, 0, len(issues))
	for _, i := range issues {
		out = append(out, i.Title)
	}
	return out
}

func TestListIssues(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	other, err := e.s.CreateProject(ctx, e.org.ID, "Worker", "go")
	if err != nil {
		t.Fatal(err)
	}
	add := func(projectID int64, title string, events int) store.Issue {
		for n := range events {
			c := e.enqueue(projectID, fmt.Sprint(title, n))
			ev := e.event(c[0], title, e.clock.now())
			ev.Title, ev.Culprit = title, "app in "+title
			e.save(ev)
		}
		e.clock.advance(time.Minute)
		page, err := e.s.ListIssues(ctx, store.IssueFilter{OrganizationID: e.org.ID, Query: title, Limit: 1})
		if err != nil || len(page.Issues) != 1 {
			t.Fatalf("issue %q not found: %v", title, err)
		}
		return page.Issues[0]
	}
	add(e.project.ID, "KeyError: 'cart'", 3)
	lowered := add(e.project.ID, "ValueError: 100%_off", 1)
	resolved := add(e.project.ID, "TimeoutError", 2)
	add(other.ID, "panic: nil map", 5)
	if _, err := e.s.UpdateIssues(ctx, e.org.ID, []int64{resolved.ID}, store.IssueChange{Status: store.IssueResolved}); err != nil {
		t.Fatal(err)
	}
	if lowered.Priority != store.PriorityHigh {
		t.Errorf("new error priority = %s, want high", lowered.Priority)
	}
	if _, err := e.s.UpdateIssues(ctx, e.org.ID, []int64{lowered.ID}, store.IssueChange{Priority: store.PriorityLow}); err != nil {
		t.Fatal(err)
	}

	list := func(f store.IssueFilter) []string {
		t.Helper()
		f.OrganizationID = e.org.ID
		if f.Limit == 0 {
			f.Limit = 10
		}
		page, err := e.s.ListIssues(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return titles(page.Issues)
	}
	for name, tc := range map[string]struct {
		filter store.IssueFilter
		want   []string
	}{
		"newest first": {store.IssueFilter{}, []string{"panic: nil map", "TimeoutError", "ValueError: 100%_off", "KeyError: 'cart'"}},
		"newest issue": {store.IssueFilter{Sort: store.SortFirstSeen}, []string{"panic: nil map", "TimeoutError", "ValueError: 100%_off", "KeyError: 'cart'"}},
		"most events":  {store.IssueFilter{Sort: store.SortEvents}, []string{"panic: nil map", "KeyError: 'cart'", "TimeoutError", "ValueError: 100%_off"}},
		"one project":  {store.IssueFilter{ProjectIDs: []int64{other.ID}}, []string{"panic: nil map"}},
		"unresolved":   {store.IssueFilter{Status: store.IssueUnresolved, ProjectIDs: []int64{e.project.ID}}, []string{"ValueError: 100%_off", "KeyError: 'cart'"}},
		"resolved":     {store.IssueFilter{Status: store.IssueResolved}, []string{"TimeoutError"}},
		"high":         {store.IssueFilter{Priorities: []store.IssuePriority{store.PriorityHigh}}, []string{"panic: nil map", "TimeoutError", "KeyError: 'cart'"}},
		"low":          {store.IssueFilter{Priorities: []store.IssuePriority{store.PriorityLow}}, []string{"ValueError: 100%_off"}},
		"text":         {store.IssueFilter{Query: "  keyerror "}, []string{"KeyError: 'cart'"}},
		"culprit":      {store.IssueFilter{Query: "in panic"}, []string{"panic: nil map"}},
		"literal %":    {store.IssueFilter{Query: "100%_"}, []string{"ValueError: 100%_off"}},
		"wildcards":    {store.IssueFilter{Query: "1_0"}, nil},
	} {
		if got := list(tc.filter); fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}

	// Paging visits every issue once, even when the sort value ties.
	for _, sort := range []store.IssueSort{store.SortLastSeen, store.SortEvents, store.SortUsers} {
		var seen []string
		cursor := ""
		for range 10 {
			page, err := e.s.ListIssues(ctx, store.IssueFilter{OrganizationID: e.org.ID, Sort: sort, Cursor: cursor, Limit: 1})
			if err != nil {
				t.Fatal(err)
			}
			seen = append(seen, titles(page.Issues)...)
			if cursor = page.NextCursor; cursor == "" {
				break
			}
		}
		if len(seen) != 4 || fmt.Sprint(seen) != fmt.Sprint(list(store.IssueFilter{Sort: sort})) {
			t.Errorf("paging by %s: %q", sort, seen)
		}
	}

	page, _ := e.s.ListIssues(ctx, store.IssueFilter{OrganizationID: e.org.ID, Limit: 1})
	for _, bad := range []store.IssueFilter{
		{Sort: store.SortEvents, Cursor: page.NextCursor},
		{Cursor: "not a cursor"},
	} {
		bad.OrganizationID, bad.Limit = e.org.ID, 1
		if _, err := e.s.ListIssues(ctx, bad); !errors.Is(err, store.ErrBadCursor) {
			t.Errorf("cursor %q: %v", bad.Cursor, err)
		}
	}

	// Another organization sees none of it and cannot change it.
	otherOrg, _ := e.s.CreateOrganization(ctx, "Other", e.owner.ID)
	if page, _ := e.s.ListIssues(ctx, store.IssueFilter{OrganizationID: otherOrg.ID, Limit: 10}); len(page.Issues) != 0 {
		t.Errorf("other organization sees %q", titles(page.Issues))
	}
	if _, err := e.s.IssueInOrganization(ctx, otherOrg.ID, resolved.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("other organization reads the issue: %v", err)
	}
	if n, err := e.s.UpdateIssues(ctx, otherOrg.ID, []int64{resolved.ID}, store.IssueChange{Status: store.IssueIgnored}); n != 0 || err != nil {
		t.Errorf("other organization changed %d issues: %v", n, err)
	}
	if i, _ := e.s.IssueInOrganization(ctx, e.org.ID, resolved.ID); i.Status != store.IssueResolved {
		t.Errorf("status = %s", i.Status)
	}

	// Changing priority leaves the status alone, and later events leave the priority alone.
	c := e.enqueue(e.project.ID, "one more")
	e.save(e.event(c[0], "ValueError: 100%_off", e.clock.now()))
	lowered, _ = e.s.IssueInOrganization(ctx, e.org.ID, lowered.ID)
	if lowered.Priority != store.PriorityLow || lowered.Status != store.IssueUnresolved || lowered.TimesSeen != 2 {
		t.Errorf("after a new event: priority %s, status %s, %d events", lowered.Priority, lowered.Status, lowered.TimesSeen)
	}
}

func TestPriorityForLevel(t *testing.T) {
	for level, want := range map[string]store.IssuePriority{
		"fatal": store.PriorityHigh, "error": store.PriorityHigh, "warning": store.PriorityMedium,
		"info": store.PriorityLow, "debug": store.PriorityLow,
	} {
		if got := store.PriorityForLevel(level); got != want {
			t.Errorf("%s: %s, want %s", level, got, want)
		}
	}
}

func TestIssueEvents(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	start := e.clock.now()
	for n := range 3 {
		c := e.enqueue(e.project.ID, fmt.Sprint("e", n))
		ev := e.event(c[0], "h", e.clock.now())
		ev.Release = fmt.Sprint("1.", n)
		e.save(ev)
		e.clock.advance(90 * time.Minute)
	}
	issue := e.issues()[0]

	for _, tc := range []struct{ which, id, older, newer string }{
		{store.LatestEvent, "e2", "e1", ""},
		{store.OldestEvent, "e0", "", "e1"},
		{"e1", "e1", "e0", "e2"},
	} {
		got, err := e.s.EventOfIssue(ctx, issue.ID, tc.which)
		if err != nil {
			t.Fatal(err)
		}
		if got.EventID != tc.id || got.Older != tc.older || got.Newer != tc.newer || len(got.Payload) == 0 {
			t.Errorf("%s = %s (older %q, newer %q)", tc.which, got.EventID, got.Older, got.Newer)
		}
	}
	if _, err := e.s.EventOfIssue(ctx, issue.ID, "missing"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("missing event: %v", err)
	}

	first, _ := e.s.IssueEventsPage(ctx, issue.ID, 0, 2)
	rest, _ := e.s.IssueEventsPage(ctx, issue.ID, first[len(first)-1].ID, 2)
	if len(first) != 2 || first[0].EventID != "e2" || len(rest) != 1 || rest[0].EventID != "e0" || rest[0].Release != "1.0" {
		t.Errorf("pages = %+v, %+v", first, rest)
	}

	hourly, err := e.s.IssuesHourly(ctx, []int64{issue.ID}, start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got := hourly[issue.ID]; len(got) != 2 || got[0].Count != 1 || !got[1].Hour.Equal(start.Add(3*time.Hour)) {
		t.Errorf("hourly = %+v", got)
	}

	releases, _ := e.s.Releases(ctx, e.project.ID, 2)
	if len(releases) != 2 || releases[0].Version != "1.2" || releases[1].Version != "1.1" {
		t.Errorf("releases = %+v", releases)
	}
}

func TestProjectOverview(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	start := e.clock.now().Truncate(time.Hour)
	for n, at := range []time.Time{start.Add(-10 * 24 * time.Hour), start, start.Add(time.Minute)} {
		c := e.enqueue(e.project.ID, fmt.Sprint("old", n))
		e.save(e.event(c[0], "old", at))
	}
	for n, hash := range []string{"fresh", "fixed"} {
		c := e.enqueue(e.project.ID, fmt.Sprint("new", n))
		e.save(e.event(c[0], hash, start))
	}
	page, _ := e.s.ListIssues(ctx, store.IssueFilter{OrganizationID: e.org.ID, Limit: 10})
	for _, i := range page.Issues {
		if i.Title == "Error new1" {
			if _, err := e.s.UpdateIssues(ctx, e.org.ID, []int64{i.ID}, store.IssueChange{Status: store.IssueResolved}); err != nil {
				t.Fatal(err)
			}
		}
	}

	c, err := e.s.ProjectIssueCounts(ctx, e.project.ID, start.Add(-7*24*time.Hour))
	if err != nil || c != (store.ProjectIssueCounts{Unresolved: 2, HighPriority: 2, New: 2}) {
		t.Errorf("counts = %+v, %v", c, err)
	}
	hourly, err := e.s.ProjectHourly(ctx, e.project.ID, start.Add(-time.Hour))
	if err != nil || len(hourly) != 1 || hourly[0].Count != 4 || !hourly[0].Hour.Equal(start) {
		t.Errorf("hourly = %+v, %v", hourly, err)
	}
}
