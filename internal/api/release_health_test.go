package api

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/health"
	"github.com/traceletsh/tracelet/internal/store"
)

func TestReleaseHealth(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	var web, api projectJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", createProjectRequest{Name: "Web", Platform: "javascript"}).decode(t, &web)
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", createProjectRequest{Name: "API", Platform: "node"}).decode(t, &api)

	ctx := t.Context()
	now := e.clock()
	session := func(release, sid, user string, o health.Outcome, at time.Time) health.Report {
		return health.Report{Kind: health.Session, Release: release, Environment: "production", Started: at, SessionID: sid,
			User: health.HashUser(web.ID, user), Outcome: o, Count: 1}
	}
	err := e.store.RecordHealth(ctx, web.ID, []health.Report{
		session("web@1", "a", "u1", health.Healthy, now.Add(-3*time.Hour)),
		session("web@1", "b", "u2", health.Crashed, now.Add(-3*time.Hour)),
	})
	if err != nil {
		t.Fatal(err)
	}
	e.advance(time.Minute)
	err = e.store.RecordHealth(ctx, web.ID, []health.Report{
		session("web@2/rc", "c", "u1", health.Healthy, now.Add(-time.Hour)),
		session("web@2/rc", "d", "u2", health.Errored, now.Add(-time.Hour)),
		session("web@2/rc", "e", "u3", health.Healthy, now),
		session("web@2/rc", "f", "u3", health.Unhandled, now),
	})
	if err != nil {
		t.Fatal(err)
	}
	err = e.store.RecordHealth(ctx, api.ID, []health.Report{
		{Kind: health.Request, Release: "api@7", Environment: "production", Started: now, Outcome: health.Healthy, Count: 99},
		{Kind: health.Request, Release: "api@7", Environment: "production", Started: now, Outcome: health.Crashed, Count: 1},
	})
	if err != nil {
		t.Fatal(err)
	}

	var list []releaseHealthJSON
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/releases/health", nil).decode(t, &list)
	byVersion := map[string]releaseHealthJSON{}
	for _, r := range list {
		byVersion[r.Version] = r
	}
	if len(list) != 3 {
		t.Fatalf("list = %+v", list)
	}
	rc := byVersion["web@2/rc"]
	if rc.Sessions.Total != 4 || rc.Sessions.Failed != 1 || rc.Sessions.Errored != 1 || *rc.Sessions.CrashFree != 0.75 ||
		rc.Users.Total != 3 || *rc.Users.CrashFree != 2.0/3 || *rc.Adoption != 4.0/6 || rc.Requests.CrashFree != nil {
		t.Errorf("rc = %+v", rc)
	}
	apiRel := byVersion["api@7"]
	if *apiRel.Requests.CrashFree != 0.99 || *apiRel.Adoption != 1 || apiRel.Users.CrashFree != nil {
		t.Errorf("api = %+v", apiRel)
	}

	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/releases/health?project="+api.Slug, nil).decode(t, &list)
	if len(list) != 1 {
		t.Errorf("api list = %+v", list)
	}
	owner.expect(http.StatusBadRequest, "GET", "/api/v1/organizations/default/releases/health?period=1y", nil)

	var detail releaseDetailJSON
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/"+web.Slug+"/releases/"+url.PathEscape("web@2/rc")+"?period=24h", nil).decode(t, &detail)
	if detail.Previous == nil || detail.Previous.Version != "web@1" || *detail.Previous.Sessions.CrashFree != 0.5 ||
		len(detail.Series) != 2 || detail.Series[1].Sessions.Failed != 1 {
		t.Errorf("detail = %+v", detail)
	}
	owner.expect(http.StatusNotFound, "GET", "/api/v1/organizations/default/projects/"+web.Slug+"/releases/nope", nil)
}

func TestReleaseNewIssuesAndDeploys(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	var web, api projectJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", createProjectRequest{Name: "Web", Platform: "javascript"}).decode(t, &web)
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", createProjectRequest{Name: "API", Platform: "node"}).decode(t, &api)
	ctx := t.Context()
	now := e.clock()
	for i, release := range []string{"web@1", "web@2"} {
		err := e.store.RecordHealth(ctx, web.ID, []health.Report{{
			Kind: health.Session, Release: release, Environment: "production", Started: now, SessionID: release,
			User: health.HashUser(web.ID, "u"), Outcome: health.Healthy, Count: 1,
		}})
		if err != nil {
			t.Fatal(i, err)
		}
	}
	e.saveIssueEvent(web.ID, "e1", "old", "old", "web@1", now.Add(-time.Hour))
	e.saveIssueEvent(web.ID, "e2", "old", "old", "web@2", now)
	e.saveIssueEvent(web.ID, "e3", "b", "b", "web@2", now)
	e.saveIssueEvent(web.ID, "e4", "c", "c", "web@2", now)
	e.saveIssueEvent(api.ID, "e5", "d", "d", "web@2", now)

	var list []releaseHealthJSON
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/releases/health?project="+web.Slug, nil).decode(t, &list)
	got := map[string]int64{}
	for _, r := range list {
		got[r.Version] = r.NewIssues
	}
	if len(got) != 2 || got["web@1"] != 1 || got["web@2"] != 2 {
		t.Errorf("new issues = %v", got)
	}

	p, err := e.store.ProjectByID(ctx, web.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []struct {
		project int64
		env     string
		at      time.Time
	}{
		{web.ID, "staging", now.Add(-2 * time.Hour)},
		{web.ID, "production", now.Add(-time.Hour)},
		{api.ID, "elsewhere", now},
	} {
		if _, err := e.store.CreateDeploy(ctx, p.OrganizationID, []int64{d.project}, "web@2", store.Deploy{Environment: d.env, FinishedAt: d.at}); err != nil {
			t.Fatal(err)
		}
	}
	var detail releaseDetailJSON
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/"+web.Slug+"/releases/web@2", nil).decode(t, &detail)
	if len(detail.Deploys) != 2 || detail.Deploys[0].Environment != "production" || detail.Deploys[1].Environment != "staging" || detail.NewIssues != 2 {
		t.Errorf("detail = %+v", detail)
	}
}
