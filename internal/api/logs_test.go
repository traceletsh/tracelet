package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/logs"
	"github.com/traceletsh/tracelet/internal/store"
)

func apiLog(projectID int64, at time.Time, level logs.Level, body string) store.Log {
	return store.Log{ProjectID: projectID, ReceivedAt: at, Record: logs.Record{
		Time: at, Severity: level.Severity(), SeverityText: string(level), Body: body, Pattern: logs.PatternOf(body),
		Release: "web@1.0", Environment: "production", Source: logs.SourceSentry,
	}}
}

type logsPage struct {
	Logs []struct {
		ID         int64            `json:"id"`
		Time       time.Time        `json:"time"`
		Level      string           `json:"level"`
		Body       string           `json:"body"`
		TraceID    *string          `json:"trace_id"`
		Logger     *string          `json:"logger"`
		Attributes map[string]any   `json:"attributes"`
		Project    issueProjectJSON `json:"project"`
	} `json:"logs"`
	NextCursor *string `json:"next_cursor"`
}

func TestLogs(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	var web, worker, foreign projectJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", createProjectRequest{Name: "Web", Platform: "javascript"}).decode(t, &web)
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", createProjectRequest{Name: "Worker", Platform: "go"}).decode(t, &worker)
	var other organizationJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations", organizationRequest{Name: "Second"}).decode(t, &other)
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/"+other.Slug+"/projects", createProjectRequest{Name: "Elsewhere", Platform: "go"}).decode(t, &foreign)

	now := e.clock()
	declined := apiLog(worker.ID, now.Add(-30*time.Minute), logs.LevelError, "Card declined for order 42")
	declined.TraceID, declined.SpanID, declined.Logger = apiTrace, "a560905fb698b619", "payments"
	declined.Attributes = map[string]any{"order_id": json.Number("42")}
	records := []store.Log{
		apiLog(web.ID, now.Add(-2*time.Hour), logs.LevelInfo, "Page loaded in 120 ms"),
		apiLog(web.ID, now.Add(-90*time.Minute), logs.LevelInfo, "Page loaded in 80 ms"),
		apiLog(worker.ID, now.Add(-40*time.Minute), logs.LevelWarn, "Queue is slow"),
		declined,
		apiLog(worker.ID, now.Add(-3*24*time.Hour), logs.LevelInfo, "Old news"),
		apiLog(foreign.ID, now.Add(-time.Minute), logs.LevelFatal, "Secret"),
	}
	if err := e.store.InsertLogs(t.Context(), records); err != nil {
		t.Fatal(err)
	}

	var page logsPage
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/logs", nil).decode(t, &page)
	if len(page.Logs) != 4 || page.NextCursor != nil {
		t.Fatalf("logs = %+v", page)
	}
	if l := page.Logs[0]; l.Body != "Card declined for order 42" || l.Level != "error" || l.Project.Slug != worker.Slug ||
		l.TraceID == nil || *l.TraceID != apiTrace || l.Logger == nil || l.Attributes["order_id"] != float64(42) {
		t.Errorf("first log = %+v", l)
	}
	bodies := func(query string) string {
		t.Helper()
		var p logsPage
		owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/logs?"+query, nil).decode(t, &p)
		out := []string{}
		for _, l := range p.Logs {
			out = append(out, l.Body)
		}
		return strings.Join(out, "|")
	}
	since := url.QueryEscape(now.Add(-100 * time.Minute).Format(time.RFC3339))
	until := url.QueryEscape(now.Add(-35 * time.Minute).Format(time.RFC3339))
	for query, want := range map[string]string{
		"period=7d":           "Card declined for order 42|Queue is slow|Page loaded in 80 ms|Page loaded in 120 ms|Old news",
		"project=" + web.Slug: "Page loaded in 80 ms|Page loaded in 120 ms",
		"level=warning":       "Card declined for order 42|Queue is slow",
		"query=order_id%3A42": "Card declined for order 42",
		"query=loaded+80":     "Page loaded in 80 ms",
		"pattern=" + url.QueryEscape("Page loaded in {} ms"): "Page loaded in 80 ms|Page loaded in 120 ms",
		"trace=" + apiTrace:                            "Card declined for order 42",
		"trace=" + apiTrace + "&order=oldest":          "Card declined for order 42",
		"trace=" + apiTrace + "&span=a560905fb698b619": "Card declined for order 42",
		"trace=" + apiTrace + "&span=b560905fb698b619": "",
		"since=" + since + "&until=" + until:           "Queue is slow|Page loaded in 80 ms",
		"environment=staging":                          "",
		"limit=1":                                      "Card declined for order 42",
		"period=1h&order=oldest":                       "Queue is slow|Card declined for order 42",
	} {
		if got := bodies(query); got != want {
			t.Errorf("%s: %s, want %s", query, got, want)
		}
	}
	for _, bad := range []string{"period=1y", "level=loud", "trace=nope", "order=up", "limit=0", "limit=5000",
		"since=yesterday&until=" + until, "since=" + until + "&until=" + since, "since=" + since, "project=nope", "cursor=x",
		"span=a560905fb698b619", "trace=" + apiTrace + "&span=nope"} {
		if r := owner.do("GET", "/api/v1/organizations/default/logs?"+bad, nil); r.status != http.StatusBadRequest {
			t.Errorf("%s: status %d", bad, r.status)
		}
	}
	var elsewhere logsPage
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/"+other.Slug+"/logs", nil).decode(t, &elsewhere)
	if len(elsewhere.Logs) != 1 || elsewhere.Logs[0].Body != "Secret" {
		t.Errorf("other organization's logs = %+v", elsewhere)
	}

	var volume struct {
		HasLogs       bool  `json:"has_logs"`
		BucketSeconds int64 `json:"bucket_seconds"`
		Buckets       []struct {
			Start  time.Time        `json:"start"`
			Counts map[string]int64 `json:"counts"`
		} `json:"buckets"`
	}
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/logs/volume", nil).decode(t, &volume)
	if volume.BucketSeconds != 30*60 || len(volume.Buckets) < 48 || len(volume.Buckets) > 49 {
		t.Fatalf("volume has %d buckets of %ds", len(volume.Buckets), volume.BucketSeconds)
	}
	var total, errs int64
	for _, b := range volume.Buckets {
		for _, n := range b.Counts {
			total += n
		}
		errs += b.Counts["error"]
	}
	if total != 4 || errs != 1 || len(volume.Buckets[0].Counts) != 6 {
		t.Errorf("volume counts %d records, %d errors: %+v", total, errs, volume.Buckets[0])
	}
	if !volume.HasLogs {
		t.Error("volume says nothing was ever logged")
	}
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/logs/volume?period=1h&environment=staging", nil).decode(t, &volume)
	if !volume.HasLogs {
		t.Error("an empty window hides that records were logged")
	}
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/logs/volume?trace="+apiTrace, nil).decode(t, &volume)
	if len(volume.Buckets) != 0 {
		t.Errorf("trace volume = %+v", volume)
	}

	var patterns struct {
		Start         *time.Time `json:"start"`
		BucketSeconds int64      `json:"bucket_seconds"`
		Patterns      []struct {
			Pattern string           `json:"pattern"`
			Count   int64            `json:"count"`
			Level   string           `json:"level"`
			Sample  string           `json:"sample"`
			Series  []int64          `json:"series"`
			Project issueProjectJSON `json:"project"`
		} `json:"patterns"`
	}
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/logs/patterns", nil).decode(t, &patterns)
	if len(patterns.Patterns) != 3 || patterns.Start == nil || patterns.BucketSeconds != 3600 {
		t.Fatalf("patterns = %+v", patterns)
	}
	if p := patterns.Patterns[0]; p.Pattern != "Page loaded in {} ms" || p.Count != 2 || p.Level != "info" ||
		p.Project.Slug != web.Slug || len(p.Series) < 24 || len(p.Series) > 25 || sum(p.Series) != 2 {
		t.Errorf("top pattern = %+v", p)
	}
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/logs/patterns?level=error", nil).decode(t, &patterns)
	if len(patterns.Patterns) != 1 || patterns.Patterns[0].Level != "error" {
		t.Errorf("error patterns = %+v", patterns)
	}

	var setup logSetupJSON
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/logs/setup?project="+worker.Slug, nil).decode(t, &setup)
	if g := setup.Sentry; len(g) != 1 || g[0].ID != "go" || !strings.Contains(g[0].Steps[1].Code, fmt.Sprintf("/%d", worker.ID)) {
		t.Errorf("sentry guides = %+v", g)
	}
	if len(setup.OTel) == 0 {
		t.Fatal("no OpenTelemetry guides")
	}
	if g := setup.OTel[0].Guides; len(g) != 1 || g[0].ID != "go" || !strings.Contains(g[0].Steps[1].Code, "OTEL_SERVICE_NAME="+worker.Slug+"\n") ||
		!slices.ContainsFunc(g[0].Steps, func(s setupStepJSON) bool { return strings.Contains(s.Code, "otelslog") }) {
		t.Errorf("otel guides = %+v", g)
	}
	// A browser project gets the browser's Sentry guide; OpenTelemetry has none for it, so all
	// are listed.
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/logs/setup", nil).decode(t, &setup)
	if len(setup.Sentry) != 1 || setup.Sentry[0].ID != "browser" || len(setup.OTel[0].Guides) != 4 {
		t.Errorf("browser project: sentry %+v, otel %d guides", setup.Sentry, len(setup.OTel[0].Guides))
	}
	owner.expect(http.StatusNotFound, "GET", "/api/v1/organizations/default/logs/setup?project=nope", nil)
	e.client().expect(http.StatusUnauthorized, "GET", "/api/v1/organizations/default/logs", nil)
}

func TestOrganizationRetentionOverrides(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	var org organizationJSON
	owner.expect(http.StatusOK, "PATCH", "/api/v1/organizations/default",
		map[string]any{"trace_retention_days": 7, "log_retention_days": 3}).decode(t, &org)
	if org.TraceRetentionDays == nil || *org.TraceRetentionDays != 7 || org.LogRetentionDays == nil || *org.LogRetentionDays != 3 || org.RetentionDays != nil {
		t.Fatalf("org = %+v", org)
	}
	owner.expect(http.StatusOK, "PATCH", "/api/v1/organizations/default", map[string]any{"log_retention_days": nil}).decode(t, &org)
	if org.LogRetentionDays != nil || org.TraceRetentionDays == nil {
		t.Errorf("after clearing logs: %+v", org)
	}
	if r := owner.do("PATCH", "/api/v1/organizations/default", map[string]any{"log_retention_days": 0}); r.status != http.StatusBadRequest {
		t.Errorf("zero days: status %d", r.status)
	}
}
