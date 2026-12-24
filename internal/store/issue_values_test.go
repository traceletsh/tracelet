package store_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/store"
)

func TestIssueValues(t *testing.T) {
	e := newIssueEnv(t)
	e.s.SetMaxTagValues(2)
	start := e.clock.now()
	send := func(id, env, release string, at time.Time, tags map[string]string) {
		c := e.enqueue(e.project.ID, id)
		ev := e.event(c[0], "checkout", at)
		ev.Environment, ev.Release, ev.Tags = env, release, tags
		e.save(ev)
	}
	send("a", "production", "1.0", start, map[string]string{"browser": "Chrome", "request_id": "r1"})
	send("b", "production", "1.1", start.Add(time.Hour), map[string]string{"browser": "Chrome", "request_id": "r2"})
	send("c", "staging", "", start.Add(-time.Hour), map[string]string{"browser": "Firefox", "request_id": "r3"})
	send("a", "development", "9.9", start, map[string]string{"browser": "Duplicate"})

	issue := e.issues()[0]
	type seen struct {
		n           int
		first, last time.Time
	}
	row := func(query string, args ...any) seen {
		t.Helper()
		var (
			s           seen
			first, last int64
		)
		err := e.d.Read.QueryRowContext(t.Context(), e.d.Rebind(query), args...).Scan(&s.n, &first, &last)
		if err != nil {
			t.Fatalf("%s %v: %v", query, args, err)
		}
		s.first, s.last = time.UnixMilli(first).UTC(), time.UnixMilli(last).UTC()
		return s
	}
	env := func(name string) seen {
		return row(`SELECT times_seen, first_seen_at, last_seen_at FROM issue_environments WHERE issue_id = ? AND environment = ?`, issue.ID, name)
	}
	if got := env("production"); got != (seen{2, start, start.Add(time.Hour)}) {
		t.Errorf("production = %+v", got)
	}
	if got := env("staging"); got.n != 1 || !got.first.Equal(start.Add(-time.Hour)) {
		t.Errorf("staging = %+v", got)
	}
	if got := row(`SELECT times_seen, first_seen_at, last_seen_at FROM issue_releases WHERE issue_id = ? AND release = ?`, issue.ID, "1.1"); got.n != 1 {
		t.Errorf("release 1.1 = %+v", got)
	}
	tag := func(k, v string) seen {
		return row(`SELECT times_seen, first_seen_at, last_seen_at FROM issue_tags WHERE issue_id = ? AND key = ? AND value = ?`, issue.ID, k, v)
	}
	if got := tag("browser", "Chrome"); got != (seen{2, start, start.Add(time.Hour)}) {
		t.Errorf("Chrome = %+v", got)
	}
	if got := tag("browser", "Firefox"); got.n != 1 {
		t.Errorf("Firefox = %+v", got)
	}

	// A duplicate event changes nothing, and a key past its bound takes no new values.
	for name, n := range map[string]int{
		`SELECT count(*) FROM issue_environments WHERE issue_id = ?`:                          2,
		`SELECT count(*) FROM issue_releases WHERE issue_id = ?`:                              2,
		`SELECT count(*) FROM issue_tags WHERE issue_id = ? AND key = 'browser'`:              2,
		`SELECT count(*) FROM issue_tags WHERE issue_id = ? AND key = 'request_id'`:           2,
		`SELECT count(*) FROM issue_tags WHERE issue_id = ? AND value IN ('r3', 'Duplicate')`: 0,
	} {
		if got := e.count(name, issue.ID); got != n {
			t.Errorf("%s: %d, want %d", name, got, n)
		}
	}

	// Values still count once a key is full.
	send("d", "production", "1.1", start.Add(2*time.Hour), map[string]string{"browser": "Firefox", "request_id": "r1"})
	if got := tag("request_id", "r1"); got.n != 2 || !got.last.Equal(start.Add(2*time.Hour)) {
		t.Errorf("r1 = %+v", got)
	}
	if got := tag("browser", "Firefox"); got.n != 2 {
		t.Errorf("Firefox = %+v", got)
	}

	facets, err := e.s.IssueTagFacets(t.Context(), issue.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range facets {
		got = append(got, fmt.Sprintf("%s=%s(%d) %d/%d capped=%v", f.Key, f.Values[0].Value, f.Values[0].Count, f.Distinct, f.Total, f.Capped))
	}
	want := []string{
		"browser=Chrome(2) 2/4 capped=true",
		"environment=production(3) 2/4 capped=false",
		"release=1.1(2) 2/3 capped=false",
		"request_id=r1(2) 2/3 capped=true",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("facets = %q\nwant     %q", got, want)
	}
	browser, err := e.s.IssueTagValues(t.Context(), issue.ID, "browser", 10)
	if err != nil || len(browser.Values) != 2 || browser.Values[1].Value != "Firefox" || !browser.Values[1].FirstSeenAt.Equal(start.Add(-time.Hour)) {
		t.Errorf("browser values = %+v, %v", browser, err)
	}
	if none, err := e.s.IssueTagValues(t.Context(), issue.ID, "nope", 10); err != nil || none.Key != "nope" || len(none.Values) != 0 {
		t.Errorf("unknown key = %+v, %v", none, err)
	}
}

func TestIssueTagsUnlimited(t *testing.T) {
	e := newIssueEnv(t)
	e.s.SetMaxTagValues(-1)
	for n := range 5 {
		c := e.enqueue(e.project.ID, fmt.Sprint("e", n))
		ev := e.event(c[0], "checkout", e.clock.now())
		ev.Tags = map[string]string{"request_id": fmt.Sprint("r", n)}
		e.save(ev)
	}
	if got := e.count(`SELECT count(*) FROM issue_tags WHERE key = 'request_id'`); got != 5 {
		t.Errorf("request ids kept = %d, want 5", got)
	}
}

func TestListIssuesInScope(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	now := e.clock.now().Truncate(time.Hour).Add(30 * time.Minute)
	n := 0
	send := func(hash, env, release, user string, at time.Time) {
		n++
		c := e.enqueue(e.project.ID, fmt.Sprint(hash, n))
		ev := e.event(c[0], hash, at)
		ev.Title, ev.Environment, ev.Release, ev.UserKey = hash, env, release, user
		e.save(ev)
	}
	for _, u := range []string{"u1", "u2", "u3"} {
		send("old-and-new", "production", "1.0", u, now.Add(-48*time.Hour))
	}
	send("old-and-new", "staging", "1.1", "u3", now)
	send("fresh", "staging", "2.0", "u1", now)
	send("fresh", "staging", "2.0", "u2", now.Add(-time.Hour))
	send("stale", "production", "1.0", "", now.Add(-72*time.Hour))

	since := now.Truncate(time.Hour).Add(-23 * time.Hour)
	list := func(f store.IssueFilter) store.IssuePage {
		t.Helper()
		f.OrganizationID = e.org.ID
		if f.Limit == 0 {
			f.Limit = 10
		}
		page, err := e.s.ListIssues(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	for name, tc := range map[string]struct {
		filter store.IssueFilter
		want   []string
	}{
		"all time by events":  {store.IssueFilter{Sort: store.SortEvents}, []string{"old-and-new", "fresh", "stale"}},
		"last day by events":  {store.IssueFilter{Sort: store.SortEvents, Since: since}, []string{"fresh", "old-and-new"}},
		"last day by users":   {store.IssueFilter{Sort: store.SortUsers, Since: since}, []string{"fresh", "old-and-new"}},
		"production":          {store.IssueFilter{Environments: []string{"production"}}, []string{"old-and-new", "stale"}},
		"production last day": {store.IssueFilter{Environments: []string{"production"}, Since: since}, nil},
		"either environment":  {store.IssueFilter{Environments: []string{"staging", "nowhere"}}, []string{"fresh", "old-and-new"}},
		"seen there lately":   {store.IssueFilter{Environments: []string{"staging"}, Releases: []string{"1.0"}, Since: since}, nil},
		"release last day":    {store.IssueFilter{Releases: []string{"1.0", "1.1"}, Since: since}, []string{"old-and-new"}},
		"release":             {store.IssueFilter{Releases: []string{"2.0"}}, []string{"fresh"}},
		"unknown release":     {store.IssueFilter{Releases: []string{"9.9"}}, nil},
	} {
		if got := titles(list(tc.filter).Issues); fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}

	page := list(store.IssueFilter{Since: since, Sort: store.SortEvents})
	counts := map[string][2]int64{}
	for _, i := range page.Issues {
		counts[i.Title] = [2]int64{i.PeriodEvents, i.PeriodUsers}
	}
	if counts["old-and-new"] != [2]int64{1, 1} || counts["fresh"] != [2]int64{2, 2} {
		t.Errorf("counts in the last day = %v", counts)
	}
	if all := list(store.IssueFilter{}); all.Issues[0].PeriodEvents != all.Issues[0].TimesSeen {
		t.Errorf("without a period, counts are totals: %+v", all.Issues[0])
	}

	// Paging follows the counts within the period.
	var seen []string
	cursor := ""
	for range 5 {
		p := list(store.IssueFilter{Since: since, Sort: store.SortEvents, Cursor: cursor, Limit: 1})
		seen = append(seen, titles(p.Issues)...)
		if cursor = p.NextCursor; cursor == "" {
			break
		}
	}
	if fmt.Sprint(seen) != "[fresh old-and-new]" {
		t.Errorf("paged %q", seen)
	}

	if c, err := e.s.CountIssues(ctx, store.IssueFilter{OrganizationID: e.org.ID, Since: since}); err != nil || c[store.IssueUnresolved] != 2 {
		t.Errorf("counts = %v, %v", c, err)
	}
	if envs, err := e.s.Environments(ctx, e.org.ID, nil); err != nil || fmt.Sprint(envs) != "[staging production]" {
		t.Errorf("environments = %v, %v", envs, err)
	}
	other, _ := e.s.CreateProject(ctx, e.org.ID, "Worker", "go")
	if envs, _ := e.s.Environments(ctx, e.org.ID, []int64{other.ID}); len(envs) != 0 {
		t.Errorf("worker environments = %v", envs)
	}
	rels, err := e.s.OrganizationReleases(ctx, e.org.ID, nil, "2", 10)
	if err != nil || len(rels) != 1 || rels[0].Version != "2.0" {
		t.Errorf("releases = %+v, %v", rels, err)
	}
}
