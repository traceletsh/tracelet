package api

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/store"
)

func TestMonitors(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	var jobs projectJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", createProjectRequest{Name: "Jobs", Platform: "go"}).decode(t, &jobs)
	var other organizationJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations", organizationRequest{Name: "Second"}).decode(t, &other)
	var foreign projectJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/"+other.Slug+"/projects", createProjectRequest{Name: "Elsewhere", Platform: "go"}).decode(t, &foreign)
	member := e.joinViaInvite(owner, "default", "member@acme.test", store.RoleMember)

	org := "/api/v1/organizations/default/crons"
	name := "Nightly backup"
	hourly := &scheduleInput{Type: monitor.Crontab, Crontab: "0 * * * *", Timezone: "UTC"}
	member.expect(http.StatusForbidden, "POST", org, monitorInput{Project: jobs.Slug, Name: &name, Schedule: hourly})
	bad := &scheduleInput{Type: monitor.Crontab, Crontab: "every day", Timezone: "UTC"}
	owner.expect(http.StatusBadRequest, "POST", org, monitorInput{Project: jobs.Slug, Name: &name, Schedule: bad})
	owner.expect(http.StatusBadRequest, "POST", org, monitorInput{Project: foreign.Slug, Name: &name, Schedule: hourly})

	var created monitorJSON
	owner.expect(http.StatusCreated, "POST", org, monitorInput{Project: jobs.Slug, Name: &name, Schedule: hourly}).decode(t, &created)
	if created.Slug != "nightly-backup" || created.Schedule == nil || created.Schedule.Crontab != "0 * * * *" || created.Margin != monitor.DefaultMargin {
		t.Fatalf("created = %+v", created)
	}
	owner.expect(http.StatusBadRequest, "POST", org, monitorInput{Project: jobs.Slug, Name: &name, Schedule: hourly})

	ctx := t.Context()
	at := e.clock()
	for i, status := range []monitor.Status{monitor.OK, monitor.Error} {
		c := monitor.CheckIn{Slug: created.Slug, Status: status, Environment: "production", TraceID: "3c4c70b720d74131bda3bebf9a5a3cd2", Time: at.Add(time.Duration(i) * time.Minute)}
		if _, err := e.store.RecordCheckIn(ctx, jobs.ID, c, false, 10); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.store.RecordCheckIn(ctx, foreign.ID, monitor.CheckIn{Slug: "secret", Status: monitor.OK, Time: at}, false, 10); err != nil {
		t.Fatal(err)
	}

	var rows []monitorRowJSON
	member.expect(http.StatusOK, "GET", org, nil).decode(t, &rows)
	if len(rows) != 1 || rows[0].Environment == nil || rows[0].Environment.State != monitor.Failing || len(rows[0].Recent) != 2 || rows[0].Recent[0].Status != monitor.Error {
		t.Fatalf("rows = %+v", rows)
	}
	member.expect(http.StatusOK, "GET", org+"?environment=staging", nil).decode(t, &rows)
	if len(rows) != 0 {
		t.Fatalf("staging rows = %+v", rows)
	}

	path := org + "/" + strconv.FormatInt(created.ID, 10)
	var detail monitorDetailJSON
	member.expect(http.StatusOK, "GET", path, nil).decode(t, &detail)
	if len(detail.Environments) != 1 || detail.Environments[0].NextExpectedAt == nil {
		t.Fatalf("detail = %+v", detail)
	}
	var page runPageJSON
	member.expect(http.StatusOK, "GET", path+"/runs", nil).decode(t, &page)
	if len(page.Runs) != 2 || page.Page != 1 || page.Pages != 1 || page.Total != 2 || page.Runs[0].TraceID == nil {
		t.Fatalf("runs = %+v", page)
	}
	member.expect(http.StatusOK, "GET", path+"/runs?page=5", nil).decode(t, &page)
	if page.Page != 1 || len(page.Runs) != 2 {
		t.Errorf("past the last page = %+v", page)
	}
	member.expect(http.StatusBadRequest, "GET", path+"/runs?page=x", nil)

	var guides []setupGuideJSON
	member.expect(http.StatusOK, "GET", path+"/setup", nil).decode(t, &guides)
	if len(guides) != 4 || guides[0].ID != "go" {
		t.Fatalf("guides = %+v", guides)
	}
	goCode := guides[0].Steps[1].Code
	if !strings.Contains(goCode, `sentry.CrontabSchedule("0 * * * *")`) || !strings.Contains(goCode, "https://") || !strings.Contains(goCode, "@ingest.tracelet.test/"+strconv.FormatInt(jobs.ID, 10)) {
		t.Fatalf("go guide = %s", goCode)
	}
	if http := guides[3].Steps[1].Code; !strings.Contains(http, "https://ingest.tracelet.test/api/"+strconv.FormatInt(jobs.ID, 10)+"/cron/nightly-backup/") {
		t.Fatalf("http guide = %s", http)
	}

	muted := true
	var updated monitorJSON
	member.expect(http.StatusOK, "PATCH", path, monitorInput{Muted: &muted}).decode(t, &updated)
	if !updated.Muted {
		t.Fatalf("updated = %+v", updated)
	}
	margin := 5
	member.expect(http.StatusForbidden, "PATCH", path, monitorInput{Margin: &margin})
	zero := 0
	owner.expect(http.StatusBadRequest, "PATCH", path, monitorInput{Margin: &zero})
	daily := &scheduleInput{Type: monitor.Interval, Every: 1, Unit: "day", Timezone: "Europe/Amsterdam"}
	owner.expect(http.StatusOK, "PATCH", path, monitorInput{Margin: &margin, Schedule: daily}).decode(t, &updated)
	if updated.Margin != 5 || updated.Schedule.Every != 1 || updated.Schedule.Unit != "day" || !updated.Muted {
		t.Fatalf("updated = %+v", updated)
	}
	owner.expect(http.StatusOK, "PATCH", path, monitorInput{ClearSchedule: true}).decode(t, &updated)
	if updated.Schedule != nil {
		t.Fatalf("cleared = %+v", updated)
	}

	var foreignRows []monitorRowJSON
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/"+other.Slug+"/crons", nil).decode(t, &foreignRows)
	if len(foreignRows) != 1 {
		t.Fatalf("foreign rows = %+v", foreignRows)
	}
	owner.expect(http.StatusNotFound, "GET", org+"/"+strconv.FormatInt(foreignRows[0].ID, 10), nil)

	member.expect(http.StatusForbidden, "DELETE", path, nil)
	owner.expect(http.StatusNoContent, "DELETE", path, nil)
	owner.expect(http.StatusNotFound, "GET", path, nil)
}
