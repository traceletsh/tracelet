package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/config"
	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/store"
)

// saveIssueEvent stores an event under the issue for hash, as the digest would; its level is
// error unless given.
func (e *env) saveIssueEvent(projectID int64, eventID, hash, title, release string, at time.Time, level ...event.Level) {
	lvl := event.LevelError
	if len(level) > 0 {
		lvl = level[0]
	}
	e.t.Helper()
	ctx := e.t.Context()
	err := e.store.EnqueueEvents(ctx, []store.QueuedEvent{{ProjectID: projectID, Kind: store.KindSentryEvent, EventID: eventID, Payload: []byte("{}"), ReceivedAt: at}})
	if err != nil {
		e.t.Fatal(err)
	}
	claimed, err := e.store.ClaimEvents(ctx, store.KindSentryEvent, "test", 10, time.Minute)
	if err != nil || len(claimed) != 1 {
		e.t.Fatalf("claimed %d: %v", len(claimed), err)
	}
	payload, err := event.Encode(&event.Event{
		EventID: eventID, ProjectID: projectID, Timestamp: at, Received: at, Level: lvl,
		Platform: "python", Message: title, Release: release,
		Exceptions: []event.Exception{{Type: "ValueError", Value: title, Stacktrace: &event.Stacktrace{
			Frames: []event.Frame{{Filename: "app.py", Function: "checkout", Lineno: 12}},
		}}},
	})
	if err != nil {
		e.t.Fatal(err)
	}
	_, err = e.store.SaveEvents(ctx, []store.NewEvent{{
		QueueID: claimed[0].ID, ProjectID: projectID, EventID: eventID, Hash: hash, GroupingVersion: 1,
		Type: "error", Title: "ValueError: " + title, Culprit: "app in checkout", Metadata: `{"type":"ValueError"}`,
		Level: string(lvl), Platform: "python", Timestamp: at, ReceivedAt: at, Release: release, Payload: payload,
	}})
	if err != nil {
		e.t.Fatal(err)
	}
}

func TestIssues(t *testing.T) {
	e := newEnv(t, func(c *config.Auth) { c.SignupEnabled = true })
	owner := e.setUp()
	var shop, worker projectJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects",
		createProjectRequest{Name: "Shop", Platform: "python"}).decode(t, &shop)
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects",
		createProjectRequest{Name: "Worker", Platform: "go"}).decode(t, &worker)

	now := e.clock().Truncate(time.Hour).Add(30 * time.Minute)
	e.mu.Lock()
	e.now = now
	e.mu.Unlock()
	e.saveIssueEvent(shop.ID, "a1", "cart", "cart is empty", "1.0", now.Add(-50*time.Hour))
	e.saveIssueEvent(shop.ID, "a2", "cart", "cart is empty", "1.1", now.Add(-2*time.Hour))
	e.saveIssueEvent(shop.ID, "a3", "cart", "cart is empty", "1.1", now)
	e.saveIssueEvent(worker.ID, "b1", "queue", "queue full", "", now.Add(-time.Minute))

	const base = "/api/v1/organizations/default/issues"
	list := func(query string) issuePageJSON {
		t.Helper()
		var page issuePageJSON
		owner.expect(http.StatusOK, "GET", base+query, nil).decode(t, &page)
		return page
	}
	page := list("")
	if len(page.Issues) != 2 || page.Pages != 1 || page.Total != 2 || page.Counts[store.IssueUnresolved] != 2 || page.Counts[store.IssueIgnored] != 0 {
		t.Fatalf("issues = %+v", page)
	}
	cart := page.Issues[0]
	if cart.ShortID != "SHOP-1" || cart.Project.Slug != "shop" || cart.Events != 3 || cart.Title != "ValueError: cart is empty" ||
		*cart.FirstRelease != "1.0" || *cart.LastRelease != "1.1" || string(cart.Metadata) != `{"type":"ValueError"}` {
		t.Errorf("cart = %+v", cart)
	}
	if cart.Stats24h[23] != 1 || cart.Stats24h[21] != 1 || sum(cart.Stats24h) != 2 || cart.Hourly30d != nil {
		t.Errorf("stats_24h = %v", cart.Stats24h)
	}
	if p := list("?project=worker"); len(p.Issues) != 1 || p.Issues[0].ShortID != "WORKER-1" {
		t.Errorf("project filter = %+v", p.Issues)
	}
	if p := list("?query=" + url.QueryEscape("QUEUE")); len(p.Issues) != 1 || p.Issues[0].Title != "ValueError: queue full" {
		t.Errorf("query = %+v", p.Issues)
	}
	first := list("?limit=1&sort=events")
	if len(first.Issues) != 1 || first.Issues[0].ID != cart.ID || first.Page != 1 || first.Pages != 2 || first.Total != 2 {
		t.Fatalf("first page = %+v", first)
	}
	if next := list("?limit=1&sort=events&page=2"); len(next.Issues) != 1 || next.Issues[0].ShortID != "WORKER-1" || next.Page != 2 ||
		next.Counts[store.IssueUnresolved] != 2 {
		t.Errorf("second page = %+v", next)
	}
	if past := list("?limit=1&sort=events&page=9"); past.Page != 2 || len(past.Issues) != 1 || past.Issues[0].ShortID != "WORKER-1" {
		t.Errorf("past the last page = %+v", past)
	}
	if all := list("?status=all"); all.Total != all.Counts[store.IssueUnresolved]+all.Counts[store.IssueResolved]+all.Counts[store.IssueIgnored] {
		t.Errorf("all statuses = %+v", all)
	}
	for _, bad := range []string{"?status=open", "?sort=title", "?limit=0", "?limit=101", "?project=nope", "?page=0"} {
		if code := owner.do("GET", base+bad, nil).errorCode(t); code != "invalid" {
			t.Errorf("%s: %s", bad, code)
		}
	}

	issuePath := base + "/" + itoa(cart.ID)
	var detail issueJSON
	owner.expect(http.StatusOK, "GET", issuePath, nil).decode(t, &detail)
	if h := detail.Hourly30d; len(h) != 720 || h[719] != 1 || h[717] != 1 || h[669] != 1 || sum(h) != 3 {
		t.Errorf("hourly_30d = %v", detail.Hourly30d)
	}

	var latest issueEventJSON
	owner.expect(http.StatusOK, "GET", issuePath+"/events/latest", nil).decode(t, &latest)
	if latest.ID != "a3" || latest.Position != 3 || latest.Total != 3 || latest.NewerID != nil || *latest.OlderID != "a2" || latest.Event.Exceptions[0].Stacktrace.Frames[0].Function != "checkout" {
		t.Errorf("latest = %+v", latest)
	}
	var raw struct {
		Event map[string]any `json:"event"`
	}
	owner.expect(http.StatusOK, "GET", issuePath+"/events/latest", nil).decode(t, &raw)
	for _, stored := range []string{"project_id", "source"} {
		if _, ok := raw.Event[stored]; ok {
			t.Errorf("the API shows the stored field %q", stored)
		}
	}
	var middle issueEventJSON
	owner.expect(http.StatusOK, "GET", issuePath+"/events/a2", nil).decode(t, &middle)
	if middle.Position != 2 || *middle.OlderID != "a1" || *middle.NewerID != "a3" || middle.Event.Release != "1.1" {
		t.Errorf("a2 = %+v", middle)
	}
	owner.expect(http.StatusNotFound, "GET", issuePath+"/events/b1", nil)
	var events eventPageJSON
	owner.expect(http.StatusOK, "GET", issuePath+"/events", nil).decode(t, &events)
	if len(events.Events) != 3 || events.Events[0].ID != "a3" || *events.Events[2].Release != "1.0" || events.NextCursor != nil {
		t.Errorf("events = %+v", events)
	}

	var releases []releaseJSON
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/shop/releases", nil).decode(t, &releases)
	if len(releases) != 2 || releases[0].Version != "1.1" {
		t.Errorf("releases = %+v", releases)
	}

	var overview projectOverviewJSON
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/shop/overview", nil).decode(t, &overview)
	h := overview.Hourly14d
	if overview.Unresolved != 1 || overview.HighPriority != 1 || overview.Regressed != 0 || overview.New7d != 1 ||
		len(h) != 14*24 || sum(h) != 3 || h[len(h)-1] != 1 || h[len(h)-3] != 1 || h[len(h)-51] != 1 {
		t.Errorf("overview = %+v", overview)
	}

	// A period keeps issues seen within it and counts within it.
	p := list("?period=24h&sort=events")
	if len(p.Issues) != 2 || p.Issues[0].ShortID != "SHOP-1" || *p.Issues[0].PeriodEvents != 2 ||
		p.Issues[0].Events != 3 || len(p.Issues[0].PeriodHourly) != 24 || sum(p.Issues[0].PeriodHourly) != 2 {
		t.Errorf("last 24 hours = %+v", p.Issues)
	}
	if p := list(""); p.Issues[0].PeriodEvents != nil || p.Issues[0].PeriodHourly != nil {
		t.Errorf("without a period = %+v", p.Issues[0])
	}
	if p := list("?release=1.0&period=7d"); len(p.Issues) != 1 || p.Issues[0].ShortID != "SHOP-1" {
		t.Errorf("release 1.0 = %+v", p.Issues)
	}
	if p := list("?environment=production"); len(p.Issues) != 0 {
		t.Errorf("no environments yet = %+v", p.Issues)
	}
	for _, bad := range []string{"?period=1y", "?release=", "?environment=" + strings.Repeat("x", 201)} {
		if code := owner.do("GET", base+bad, nil).errorCode(t); code != "invalid" {
			t.Errorf("%s: %s", bad, code)
		}
	}
	var orgReleases []releaseJSON
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/releases?project=shop&query=1.", nil).decode(t, &orgReleases)
	if len(orgReleases) != 2 || orgReleases[0].Version != "1.1" {
		t.Errorf("organization releases = %+v", orgReleases)
	}
	var envs []string
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/environments", nil).decode(t, &envs)
	if envs == nil || len(envs) != 0 {
		t.Errorf("environments = %v", envs)
	}
	if code := owner.do("GET", "/api/v1/organizations/default/environments?project=nope", nil).errorCode(t); code != "invalid" {
		t.Errorf("unknown project: %s", code)
	}

	var facets []tagFacetJSON
	owner.expect(http.StatusOK, "GET", issuePath+"/tags", nil).decode(t, &facets)
	if len(facets) != 1 || facets[0].Key != "release" || facets[0].Total != 3 || facets[0].Distinct != 2 ||
		facets[0].Values[0].Value != "1.1" || facets[0].Values[0].Count != 2 || facets[0].Capped {
		t.Errorf("facets = %+v", facets)
	}
	var release, browser tagFacetJSON
	owner.expect(http.StatusOK, "GET", issuePath+"/tags/release", nil).decode(t, &release)
	if len(release.Values) != 2 || release.Values[1].Value != "1.0" {
		t.Errorf("release values = %+v", release)
	}
	owner.expect(http.StatusOK, "GET", issuePath+"/tags/browser", nil).decode(t, &browser)
	if browser.Key != "browser" || browser.Values == nil || len(browser.Values) != 0 {
		t.Errorf("browser values = %+v", browser)
	}
	owner.expect(http.StatusNotFound, "GET", base+"/999999/tags", nil)

	owner.expect(http.StatusOK, "PATCH", issuePath, map[string]string{"status": "resolved", "resolved_in_release": "1.2"}).decode(t, &detail)
	if detail.Status != "resolved" || *detail.ResolvedInRelease != "1.2" || detail.ResolvedAt == nil {
		t.Errorf("resolved = %+v", detail)
	}
	if p := list(""); len(p.Issues) != 1 || p.Issues[0].ShortID != "WORKER-1" {
		t.Errorf("unresolved after resolving = %+v", p.Issues)
	}
	if p := list("?status=resolved&project=shop"); len(p.Issues) != 1 || p.Issues[0].ID != cart.ID || p.Counts[store.IssueResolved] != 1 || p.Counts[store.IssueUnresolved] != 0 {
		t.Errorf("resolved list = %+v", p.Issues)
	}
	for _, bad := range []map[string]string{{"status": "fixed"}, {"status": "ignored", "resolved_in_release": "1.2"}} {
		if code := owner.do("PATCH", issuePath, bad).errorCode(t); code != "invalid" {
			t.Errorf("%v: %s", bad, code)
		}
	}

	var bulk map[string]int64
	owner.expect(http.StatusOK, "PATCH", base, map[string]any{"ids": []int64{cart.ID, page.Issues[1].ID}, "status": "ignored"}).decode(t, &bulk)
	if bulk["updated"] != 2 || len(list("?status=ignored").Issues) != 2 {
		t.Errorf("bulk = %v", bulk)
	}
	if code := owner.do("PATCH", base, map[string]any{"ids": []int64{}, "status": "ignored"}).errorCode(t); code != "invalid" {
		t.Errorf("empty bulk: %s", code)
	}

	// Levels narrow the list, and its tab counts with it.
	e.saveIssueEvent(worker.ID, "c1", "cache", "cache warmed", "", now, event.LevelDebug)
	if p := list("?status=all&level=debug"); len(p.Issues) != 1 || p.Issues[0].Level != "debug" ||
		p.Counts[store.IssueUnresolved] != 1 || p.Counts[store.IssueIgnored] != 0 {
		t.Errorf("debug only = %+v", p)
	}
	if p := list("?status=all&level=fatal&level=error&level=warning"); len(p.Issues) != 2 ||
		p.Counts[store.IssueIgnored] != 2 || p.Counts[store.IssueUnresolved] != 0 {
		t.Errorf("errors and warnings = %+v", p)
	}
	if code := owner.do("GET", base+"?level=critical", nil).errorCode(t); code != "invalid" {
		t.Errorf("unknown level: %s", code)
	}

	// Priority starts from the level and changes on its own, leaving the status alone.
	if p := list("?priority=low"); len(p.Issues) != 1 || p.Issues[0].Priority != "low" || p.Issues[0].Level != "debug" {
		t.Errorf("low priority = %+v", p.Issues)
	}
	owner.expect(http.StatusOK, "PATCH", issuePath, map[string]string{"priority": "low"}).decode(t, &detail)
	if detail.Priority != "low" || detail.Status != "ignored" {
		t.Errorf("lowered = %+v", detail)
	}
	owner.expect(http.StatusOK, "PATCH", base, map[string]any{"ids": []int64{page.Issues[1].ID}, "priority": "medium", "status": "unresolved"}).decode(t, &bulk)
	if p := list("?priority=high&priority=medium"); bulk["updated"] != 1 || len(p.Issues) != 1 || p.Issues[0].Priority != "medium" {
		t.Errorf("high and medium = %+v", p.Issues)
	}
	if p := list("?status=all&priority=low"); len(p.Issues) != 2 {
		t.Errorf("low = %+v", p.Issues)
	}
	for _, bad := range []map[string]string{{}, {"priority": "urgent"}} {
		if code := owner.do("PATCH", issuePath, bad).errorCode(t); code != "invalid" {
			t.Errorf("%v: %s", bad, code)
		}
	}
	if code := owner.do("GET", base+"?priority=urgent", nil).errorCode(t); code != "invalid" {
		t.Errorf("unknown priority: %s", code)
	}

	// Another organization can neither see nor change these issues.
	outsider := e.client()
	outsider.expect(http.StatusCreated, "POST", "/api/v1/auth/signup", account("Eve", "eve@example.com"))
	eveOrg := outsider.me().Organizations[0].Slug
	outsider.expect(http.StatusNotFound, "GET", base, nil)
	outsider.expect(http.StatusNotFound, "GET", "/api/v1/organizations/"+eveOrg+"/issues/"+itoa(cart.ID), nil)
	var eveBulk map[string]int64
	outsider.expect(http.StatusOK, "PATCH", "/api/v1/organizations/"+eveOrg+"/issues",
		map[string]any{"ids": []int64{cart.ID}, "status": "unresolved"}).decode(t, &eveBulk)
	if eveBulk["updated"] != 0 {
		t.Error("another organization changed an issue")
	}
	if p := outsider.do("GET", "/api/v1/organizations/"+eveOrg+"/issues", nil); p.status != http.StatusOK {
		t.Errorf("own empty list = %d", p.status)
	}
	owner.expect(http.StatusNotFound, "GET", base+"/abc", nil)
	owner.expect(http.StatusNotFound, "GET", base+"/"+fmt.Sprint(cart.ID+1000), nil)
}

func sum(values []int64) int64 {
	var n int64
	for _, v := range values {
		n += v
	}
	return n
}

func TestIssueTriage(t *testing.T) {
	e := newEnv(t, func(c *config.Auth) { c.SignupEnabled = true })
	owner := e.setUp()
	dev := e.joinViaInvite(owner, "default", "dev@example.com", store.RoleMember)
	devID := dev.me().User.ID
	var shop projectJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects",
		createProjectRequest{Name: "Shop", Platform: "python"}).decode(t, &shop)
	now := e.clock()
	e.saveIssueEvent(shop.ID, "a1", "cart", "cart is empty", "1.0", now.Add(-time.Hour))
	e.saveIssueEvent(shop.ID, "a2", "cart", "cart is empty", "1.0", now.Add(-time.Minute))
	e.saveIssueEvent(shop.ID, "b1", "queue", "queue full", "", now.Add(-time.Minute))

	const base = "/api/v1/organizations/default/issues"
	ids := func(c *client, query string) []string {
		t.Helper()
		var page issuePageJSON
		c.expect(http.StatusOK, "GET", base+query, nil).decode(t, &page)
		var out []string
		for _, i := range page.Issues {
			out = append(out, i.ShortID)
		}
		return out
	}
	var page issuePageJSON
	owner.expect(http.StatusOK, "GET", base+"?sort=events", nil).decode(t, &page)
	cart := page.Issues[0]
	path := base + "/" + itoa(cart.ID)
	var detail issueJSON

	// Assignees are members; the list filters by them.
	owner.expect(http.StatusOK, "PATCH", path, map[string]any{"assignee": devID}).decode(t, &detail)
	if detail.Assignee == nil || detail.Assignee.ID != devID || detail.Assignee.Email != "dev@example.com" || detail.Status != "unresolved" {
		t.Errorf("assigned = %+v", detail.Assignee)
	}
	if got := ids(dev, "?assignee=me"); len(got) != 1 || got[0] != "SHOP-1" {
		t.Errorf("dev's issues = %v", got)
	}
	if got := ids(owner, "?assignee="+itoa(devID)); len(got) != 1 {
		t.Errorf("by id = %v", got)
	}
	if got := ids(owner, "?assignee=none"); len(got) != 1 || got[0] != "SHOP-2" {
		t.Errorf("unassigned = %v", got)
	}
	if got := ids(owner, "?assignee=me"); len(got) != 0 {
		t.Errorf("owner's issues = %v", got)
	}
	outsider := e.client()
	outsider.expect(http.StatusCreated, "POST", "/api/v1/auth/signup", account("Eve", "eve@example.com"))
	for _, bad := range []any{outsider.me().User.ID, "dev", 0, -1} {
		if code := owner.do("PATCH", path, map[string]any{"assignee": bad}).errorCode(t); code != "invalid" {
			t.Errorf("assignee %v: %s", bad, code)
		}
	}
	if code := owner.do("GET", base+"?assignee=someone", nil).errorCode(t); code != "invalid" {
		t.Errorf("unknown assignee filter: %s", code)
	}
	owner.expect(http.StatusOK, "PATCH", path, map[string]any{"assignee": nil}).decode(t, &detail)
	if detail.Assignee != nil {
		t.Errorf("unassigned = %+v", detail.Assignee)
	}
	var bulk map[string]int64
	owner.expect(http.StatusOK, "PATCH", base, map[string]any{"ids": []int64{cart.ID}, "assignee": devID}).decode(t, &bulk)
	if bulk["updated"] != 1 {
		t.Errorf("bulk assign = %v", bulk)
	}

	// Resolving in the next release.
	owner.expect(http.StatusOK, "PATCH", path, map[string]any{"status": "resolved", "resolved_in_next_release": true}).decode(t, &detail)
	if !detail.ResolvedInNextRelease || detail.ResolvedInRelease != nil || detail.Assignee == nil {
		t.Errorf("resolved in next release = %+v", detail)
	}

	// Snoozing: counts are totals to reach, from the events so far.
	until := now.Add(24 * time.Hour).UTC().Truncate(time.Millisecond)
	owner.expect(http.StatusOK, "PATCH", path, map[string]any{"status": "ignored", "snooze": map[string]any{"until": until, "events": 10}}).decode(t, &detail)
	if s := detail.Snooze; s == nil || !s.Until.Equal(until) || *s.Events != 12 || s.Users != nil || detail.ResolvedInNextRelease {
		t.Errorf("snoozed = %+v", detail)
	}
	owner.expect(http.StatusOK, "PATCH", path, map[string]any{"status": "ignored"}).decode(t, &detail)
	if detail.Snooze != nil {
		t.Errorf("ignored for good = %+v", detail.Snooze)
	}

	for _, bad := range []map[string]any{
		{"status": "ignored", "resolved_in_next_release": true},
		{"status": "resolved", "resolved_in_next_release": true, "resolved_in_release": "2.0"},
		{"status": "resolved", "snooze": map[string]any{"events": 5}},
		{"status": "ignored", "snooze": map[string]any{}},
		{"status": "ignored", "snooze": map[string]any{"until": now.Add(-time.Minute)}},
		{"status": "ignored", "snooze": map[string]any{"until": now.Add(400 * 24 * time.Hour)}},
		{"status": "ignored", "snooze": map[string]any{"users": -1}},
	} {
		if code := owner.do("PATCH", path, bad).errorCode(t); code != "invalid" {
			t.Errorf("%v: %s", bad, code)
		}
	}
}
