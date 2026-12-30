package sentry

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/store"
)

// Check-ins as sentry-python 2.61, @sentry/node 11 and sentry-go 0.50 send them.
const (
	pythonStart = `{"type":"check_in","monitor_slug":"nightly-report","check_in_id":"41bd885e5f6641ce9c89e3a6138ef729","status":"in_progress","duration":null,"environment":"production","release":"jobs@1.0.0","monitor_config":{"schedule":{"type":"crontab","value":"*/5 * * * *"},"checkin_margin":2,"max_runtime":10,"timezone":"Europe/Amsterdam","failure_issue_threshold":2,"recovery_threshold":1},"timestamp":"2026-12-29T22:02:07.128370Z","contexts":{"trace":{"trace_id":"dc7bafa3ba74411989851f57d0df166d","span_id":"b8d6d49414869d44","parent_span_id":null}},"platform":"python"}`
	nodeError   = `{"check_in_id":"a7ccfd33043b43b18bc25d5b8137d8d8","monitor_slug":"cleanup","status":"error","release":"api@3.1.0","environment":"staging","duration":4.1961669921875e-05,"contexts":{"trace":{"trace_id":"08a3e8938b504d18946e9c41c0665a53","span_id":"b90c83c2cad910fa"}}}`
	goInterval  = `{"check_in_id":"27000e64031d420b96b04e78128b4d94","monitor_slug":"heartbeat","status":"ok","release":"worker@0.9.1","environment":"production","monitor_config":{"schedule":{"type":"interval","value":10,"unit":"minute"}}}`
)

var checkInTime = time.Date(2026, 12, 29, 22, 2, 7, 0, time.UTC)

func TestCheckInItems(t *testing.T) {
	c, err := checkIn([]byte(pythonStart), checkInTime, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != "41bd885e5f6641ce9c89e3a6138ef729" || c.Slug != "nightly-report" || c.Status != monitor.InProgress ||
		c.Duration != nil || c.Release != "jobs@1.0.0" || c.TraceID != "dc7bafa3ba74411989851f57d0df166d" || !c.Time.Equal(checkInTime) {
		t.Errorf("python = %+v", c)
	}
	if cfg := c.Config; cfg == nil || cfg.Schedule == nil || cfg.Schedule.Value != "*/5 * * * *" ||
		cfg.Schedule.Timezone != "Europe/Amsterdam" || *cfg.Margin != 2 || *cfg.MaxRuntime != 10 || *cfg.FailureThreshold != 2 {
		t.Errorf("python config = %+v", c.Config)
	}

	c, err = checkIn([]byte(nodeError), checkInTime, time.Second)
	if err != nil || c.Status != monitor.Error || c.Environment != "staging" || c.Config != nil ||
		c.Duration == nil || *c.Duration != 41*time.Microsecond+961*time.Nanosecond {
		t.Errorf("node = %+v, %v", c, err)
	}

	c, err = checkIn([]byte(goInterval), checkInTime, time.Second)
	if err != nil || c.Config.Schedule == nil || c.Config.Schedule.Type != monitor.Interval || c.Config.Schedule.Value != "10 minute" {
		t.Errorf("go = %+v, %v", c, err)
	}
}

func TestCheckInChecks(t *testing.T) {
	for name, payload := range map[string]string{
		"no slug":     `{"status":"ok"}`,
		"bad status":  `{"monitor_slug":"job","status":"missed"}`,
		"bad id":      `{"monitor_slug":"job","status":"ok","check_in_id":"latest"}`,
		"not an item": `[1]`,
	} {
		if _, err := checkIn([]byte(payload), checkInTime, time.Second); err == nil {
			t.Errorf("%s accepted", name)
		}
	}

	// A schedule that does not parse is dropped; the run still counts.
	c, err := checkIn([]byte(`{"monitor_slug":"Nightly Job","status":"ok","duration":-1,
		"monitor_config":{"schedule":{"type":"crontab","value":"every day"},"checkin_margin":1.5}}`), checkInTime, time.Second)
	if err != nil || c.Slug != "nightly-job" || c.Environment != monitor.DefaultEnvironment || c.Duration != nil ||
		c.Config == nil || c.Config.Schedule != nil || c.Config.Margin != nil {
		t.Errorf("lenient = %+v, %v", c, err)
	}
}

func TestEnvelopeCheckIns(t *testing.T) {
	h := newHarness(t)
	body := `{}` + "\n" + `{"type":"check_in"}` + "\n" + pythonStart + "\n" +
		`{"type":"check_in"}` + "\n" + `{"monitor_slug":"x","status":"bogus"}` + "\n"
	w := h.do(post("/api/42/envelope/", fixtureKey, body))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if len(h.monitors.checkIns) != 1 || h.monitors.checkIns[0].Slug != "nightly-report" || h.monitors.latest[0] {
		t.Errorf("check-ins = %+v", h.monitors.checkIns)
	}

	// Past the monitor cap, the envelope's other items still count.
	h.monitors.err = store.ErrMonitorLimit
	if w := h.do(post("/api/42/envelope/", fixtureKey, body)); w.Code != http.StatusOK {
		t.Errorf("capped envelope: %d", w.Code)
	}
}

func TestHTTPCheckIns(t *testing.T) {
	h := newHarness(t)
	get := func(path string) *httptest.ResponseRecorder {
		return h.do(httptest.NewRequest(http.MethodGet, path, nil))
	}

	w := get("/api/42/cron/nightly-report/" + fixtureKey + "/?status=in_progress&environment=prod")
	if w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), `"id":"generated"`) {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	w = get("/api/42/cron/nightly-report/" + fixtureKey + "?status=ok&check_in_id=latest&duration=1500")
	if w.Code != http.StatusAccepted {
		t.Fatalf("finish: %d %s", w.Code, w.Body)
	}
	c := h.monitors.checkIns[1]
	if !h.monitors.latest[1] || c.Status != monitor.OK || c.Duration == nil || *c.Duration != 1500*time.Millisecond {
		t.Errorf("finish = %+v", c)
	}
	if h.monitors.checkIns[0].Environment != "prod" {
		t.Errorf("start = %+v", h.monitors.checkIns[0])
	}

	// A POST may carry settings, and the key may come from the header instead of the path.
	r := post("/api/42/cron/backup/", fixtureKey,
		`{"status":"ok","monitor_config":{"schedule":{"type":"interval","value":1,"unit":"day"},"max_runtime":60}}`)
	if w := h.do(r); w.Code != http.StatusAccepted {
		t.Fatalf("post: %d %s", w.Code, w.Body)
	}
	if cfg := h.monitors.checkIns[2].Config; cfg == nil || cfg.Schedule.Value != "1 day" || *cfg.MaxRuntime != 60 {
		t.Errorf("post config = %+v", cfg)
	}

	for path, want := range map[string]int{
		"/api/42/cron/job/" + fixtureKey + "/?status=finished":       http.StatusBadRequest,
		"/api/42/cron/job/" + fixtureKey + "/?status=ok&duration=ab": http.StatusBadRequest,
		"/api/42/cron/job/?status=ok":                                http.StatusUnauthorized,
		"/api/42/cron/job/nope/?status=ok":                           http.StatusForbidden,
		"/api/42/cron/job/other/?status=ok":                          http.StatusForbidden,
	} {
		if w := get(path); w.Code != want {
			t.Errorf("%s: %d, want %d (%s)", path, w.Code, want, w.Body)
		}
	}

	h.monitors.err = store.ErrNoRun
	if w := get("/api/42/cron/job/" + fixtureKey + "/?status=ok&check_in_id=latest"); w.Code != http.StatusNotFound {
		t.Errorf("no run: %d", w.Code)
	}
	h.monitors.err = store.ErrMonitorLimit
	if w := get("/api/42/cron/job/" + fixtureKey + "/?status=ok"); w.Code != http.StatusForbidden {
		t.Errorf("capped: %d", w.Code)
	}
}

func TestCeleryBeatCheckIn(t *testing.T) {
	payload := `{"check_in_id":"6d3f8b5c1a2e4f7d9b0c8a6e4d2f1b3a","monitor_slug":"Send weekly report","status":"in_progress",
		"monitor_config":{"schedule":{"type":"crontab","value":"[0, 30] 9 * * mon-fri"},"timezone":"Europe/Amsterdam"}}`
	c, err := checkIn([]byte(payload), time.Now(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if c.Slug != "send-weekly-report" || c.Name != "Send weekly report" {
		t.Fatalf("slug %q, name %q", c.Slug, c.Name)
	}
	if c.Config == nil || c.Config.Schedule == nil || c.Config.Schedule.Value != "0,30 9 * * mon-fri" {
		t.Fatalf("config = %+v", c.Config)
	}
}
