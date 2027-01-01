package api

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/store"
	"github.com/traceletsh/tracelet/internal/uptime"
)

type fakeChecker struct{ checked []uptime.Check }

func (f *fakeChecker) Run(_ context.Context, c uptime.Check) uptime.Result {
	f.checked = append(f.checked, c)
	return uptime.Result{At: time.Now(), StatusCode: 503, Duration: 80 * time.Millisecond, Reason: uptime.ReasonStatus, Detail: "Responded 503; expected 200-299."}
}

func ptr[T any](v T) *T { return &v }

func TestUptimeChecks(t *testing.T) {
	e := newEnv(t)
	checker := &fakeChecker{}
	e.api.uptimeChecker = checker
	owner := e.setUp()
	var shop projectJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", createProjectRequest{Name: "Shop", Platform: "go"}).decode(t, &shop)
	member := e.joinViaInvite(owner, "default", "member@acme.test", store.RoleMember)

	org := "/api/v1/organizations/default/uptime"
	in := uptimeInput{Project: shop.Slug, URL: ptr("https://shop.example.com/health/")}
	member.expect(http.StatusForbidden, "POST", org, in)
	for field, bad := range map[string]uptimeInput{
		"url":             {Project: shop.Slug, URL: ptr("http://127.0.0.1:8080/")},
		"interval":        {Project: shop.Slug, URL: in.URL, Interval: ptr(10)},
		"timeout":         {Project: shop.Slug, URL: in.URL, Interval: ptr(30), Timeout: ptr(45)},
		"expected_status": {Project: shop.Slug, URL: in.URL, ExpectedStatus: ptr("ok")},
		"body_contains":   {Project: shop.Slug, URL: in.URL, Method: ptr("HEAD"), BodyContains: ptr("ok")},
		"project":         {Project: "nope", URL: in.URL},
	} {
		res := owner.expect(http.StatusBadRequest, "POST", org, bad)
		var body struct{ Error Error }
		res.decode(t, &body)
		if body.Error.Fields[field] == "" {
			t.Errorf("%s: fields = %v", field, body.Error.Fields)
		}
	}

	var tested uptimeResultJSON
	owner.expect(http.StatusOK, "POST", org+"/test", in).decode(t, &tested)
	if tested.OK || *tested.StatusCode != 503 || *tested.Reason != "status" || len(checker.checked) != 1 {
		t.Fatalf("tested = %+v", tested)
	}

	var created uptimeCheckJSON
	owner.expect(http.StatusCreated, "POST", org, in).decode(t, &created)
	if created.Name != "shop.example.com/health" || created.Interval != 60 || created.Timeout != 10 ||
		created.ExpectedStatus != "200-299" || created.FailureThreshold != uptime.DefaultFailureThreshold ||
		created.State != monitor.Pending || created.NextCheckAt == nil || created.Project.Slug != shop.Slug {
		t.Fatalf("created = %+v", created)
	}

	for range 2 {
		r := uptime.Result{At: e.clock(), StatusCode: 503, Duration: 100 * time.Millisecond, Reason: uptime.ReasonStatus, Detail: "Responded 503."}
		if _, err := e.store.RecordUptimeResult(t.Context(), created.ID, r, 0); err != nil {
			t.Fatal(err)
		}
		e.advance(time.Minute)
	}
	var rows []uptimeRowJSON
	member.expect(http.StatusOK, "GET", org, nil).decode(t, &rows)
	if len(rows) != 1 || rows[0].State != monitor.Failing || len(rows[0].Recent) != 2 || rows[0].Recent[0].OK ||
		*rows[0].Periods["24h"].Uptime != 0 || rows[0].Periods["30d"].Checks != 2 || rows[0].Periods["7d"].AvgMS != nil {
		t.Fatalf("rows = %+v", rows)
	}
	member.expect(http.StatusOK, "GET", org+"?environment=staging", nil).decode(t, &rows)
	if len(rows) != 0 {
		t.Fatalf("staging rows = %+v", rows)
	}

	path := org + "/" + strconv.FormatInt(created.ID, 10)
	var detail uptimeRowJSON
	member.expect(http.StatusOK, "GET", path, nil).decode(t, &detail)
	if detail.Since == nil || detail.Periods["24h"].Failures != 2 {
		t.Fatalf("detail = %+v", detail)
	}
	var stats uptimeStatsJSON
	member.expect(http.StatusOK, "GET", path+"/stats?period=7d", nil).decode(t, &stats)
	if stats.Bucket != 3600 || len(stats.Buckets) != 1 || stats.Buckets[0].Failures != 2 || len(stats.Downtimes) != 1 || stats.Downtimes[0].EndedAt != nil {
		t.Fatalf("stats = %+v", stats)
	}
	member.expect(http.StatusOK, "GET", path+"/stats?period=6h", nil).decode(t, &stats)
	if stats.Bucket != 300 || stats.Period != "6h" {
		t.Errorf("6h stats = %+v", stats)
	}
	member.expect(http.StatusBadRequest, "GET", path+"/stats?period=1y", nil)
	var page uptimeResultPageJSON
	member.expect(http.StatusOK, "GET", path+"/results?failed=true", nil).decode(t, &page)
	if len(page.Results) != 2 || page.Page != 1 || page.Pages != 1 || page.Total != 2 || *page.Results[0].Detail != "Responded 503." {
		t.Fatalf("results = %+v", page)
	}
	member.expect(http.StatusOK, "GET", path+"/results?page=9", nil).decode(t, &page)
	if page.Page != 1 || len(page.Results) == 0 {
		t.Errorf("a page past the end = %+v", page)
	}
	member.expect(http.StatusBadRequest, "GET", path+"/results?page=0", nil)

	var updated uptimeCheckJSON
	member.expect(http.StatusOK, "PATCH", path, uptimeInput{Muted: ptr(true), Paused: ptr(true)}).decode(t, &updated)
	if !updated.Muted || !updated.Paused || updated.NextCheckAt != nil {
		t.Fatalf("paused = %+v", updated)
	}
	member.expect(http.StatusForbidden, "PATCH", path, uptimeInput{Interval: ptr(300)})
	owner.expect(http.StatusBadRequest, "PATCH", path, uptimeInput{FailureThreshold: ptr(0)})
	owner.expect(http.StatusOK, "PATCH", path, uptimeInput{Interval: ptr(300), FailureThreshold: ptr(3), Name: ptr("Shop")}).decode(t, &updated)
	if updated.Interval != 300 || updated.FailureThreshold != 3 || updated.Name != "Shop" || !updated.Muted {
		t.Fatalf("updated = %+v", updated)
	}
	owner.expect(http.StatusOK, "PATCH", path, uptimeInput{Interval: ptr(1800)})
	member.expect(http.StatusOK, "GET", path+"/stats?period=6h", nil).decode(t, &stats)
	if stats.Bucket != 1800 {
		t.Errorf("bucket of a check every 30 minutes = %d", stats.Bucket)
	}
	owner.expect(http.StatusOK, "PATCH", path, uptimeInput{Interval: ptr(300)})

	var other organizationJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations", organizationRequest{Name: "Second"}).decode(t, &other)
	owner.expect(http.StatusNotFound, "GET", "/api/v1/organizations/"+other.Slug+"/uptime/"+strconv.FormatInt(created.ID, 10), nil)

	member.expect(http.StatusForbidden, "DELETE", path, nil)
	owner.expect(http.StatusNoContent, "DELETE", path, nil)
	owner.expect(http.StatusNotFound, "GET", path, nil)
}

func TestUptimeCheckLimit(t *testing.T) {
	e := newEnv(t)
	e.api.uptime.MaxPerProject = 1
	owner := e.setUp()
	var shop projectJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", createProjectRequest{Name: "Shop", Platform: "go"}).decode(t, &shop)
	in := uptimeInput{Project: shop.Slug, URL: ptr("https://shop.example.com/")}
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/uptime", in)
	owner.expect(http.StatusBadRequest, "POST", "/api/v1/organizations/default/uptime", in)
}
