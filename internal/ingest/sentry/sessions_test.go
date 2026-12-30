package sentry

import (
	"net/http"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/health"
)

// Captured from SDKs, with the user agent and IP address attributes left out.
const (
	// sentry_sdk 2.61.1 behind its WSGI middleware.
	pythonAggregates = `{"attrs": {"environment": "production", "release": "shop@1.9.0"}, "aggregates": [{"started": "2026-12-30T08:36:00.000000Z", "exited": 5, "errored": 2, "crashed": 1}]}`
	// @sentry/node 11.30 serving HTTP.
	nodeAggregates = `{"aggregates": [{"started": "2026-12-30T08:36:00.000Z", "exited": 4, "errored": 1, "crashed": 0}], "attrs": {"release": "api@3.1.0", "environment": "production"}}`
	// @sentry/browser on a page load, then after an unhandled error.
	browserStart     = `{"sid": "8bf4de41ecaa4f1ea1a99380c8b38b47", "init": true, "started": "2026-12-30T08:37:11.160Z", "timestamp": "2026-12-30T08:37:11.160Z", "status": "ok", "errors": 0, "did": "user-2", "attrs": {"release": "web@4.0.0", "environment": "production"}}`
	browserUnhandled = `{"sid": "8bf4de41ecaa4f1ea1a99380c8b38b47", "init": false, "started": "2026-12-30T08:37:11.160Z", "timestamp": "2026-12-30T08:37:11.462Z", "status": "unhandled", "errors": 1, "did": "user-2", "attrs": {"release": "web@4.0.0", "environment": "production"}}`
	browserHandled   = `{"sid": "034ada14935c434d8b9f953a9a8753a4", "init": false, "started": "2026-12-30T08:37:06.857Z", "timestamp": "2026-12-30T08:37:07.168Z", "status": "ok", "errors": 1, "did": "user-1", "attrs": {"release": "web@4.0.0", "environment": "production"}}`
)

func TestSessionAggregates(t *testing.T) {
	got := sessionAggregates(1, []byte(pythonAggregates))
	want := map[health.Outcome]int64{health.Healthy: 5, health.Errored: 2, health.Crashed: 1}
	if len(got) != len(want) {
		t.Fatalf("reports = %+v", got)
	}
	for _, r := range got {
		if r.Kind != health.Request || r.Release != "shop@1.9.0" || r.Environment != "production" || r.User != "" ||
			!r.Started.Equal(time.Date(2026, 12, 30, 8, 36, 0, 0, time.UTC)) || r.Count != want[r.Outcome] {
			t.Errorf("report = %+v", r)
		}
	}
	if got := sessionAggregates(1, []byte(nodeAggregates)); len(got) != 2 {
		t.Errorf("node reports = %+v", got)
	}
	for _, bad := range []string{`{"aggregates":[{"started":"2026-12-30T08:36:00Z","exited":1}]}`, `[]`, `{"attrs":{"release":"x"},"aggregates":[{"started":"soon","exited":1}]}`} {
		if got := sessionAggregates(1, []byte(bad)); len(got) != 0 {
			t.Errorf("%s: %+v", bad, got)
		}
	}
}

func TestSession(t *testing.T) {
	for _, c := range []struct {
		payload string
		outcome health.Outcome
	}{
		{browserStart, health.Healthy},
		{browserUnhandled, health.Unhandled},
		{browserHandled, health.Errored},
		{`{"sid":"a","started":1767083831,"status":"crashed","attrs":{"release":"app@1"}}`, health.Crashed},
		{`{"sid":"a","started":1767083831,"status":"abnormal","attrs":{"release":"app@1"}}`, health.Abnormal},
		{`{"sid":"a","started":1767083831,"status":"exited","attrs":{"release":"app@1"}}`, health.Healthy},
	} {
		r, ok := session(1, []byte(c.payload))
		if !ok || r.Outcome != c.outcome || r.Kind != health.Session || r.Count != 1 || r.SessionID == "" {
			t.Errorf("%s: %+v %v", c.payload, r, ok)
		}
	}
	r, _ := session(1, []byte(browserStart))
	if r.User != health.HashUser(1, "user-2") || r.User == "user-2" || r.Environment != "production" {
		t.Errorf("start = %+v", r)
	}
	if other, _ := session(2, []byte(browserStart)); other.User == r.User {
		t.Error("user hashes match across projects")
	}
	for _, bad := range []string{
		`{"sid":"a","started":1767083831,"status":"ok","attrs":{}}`,
		`{"sid":"","started":1767083831,"status":"ok","attrs":{"release":"x"}}`,
		`{"sid":"a","status":"ok","attrs":{"release":"x"}}`,
		`{"sid":"a","started":1767083831,"status":"weird","attrs":{"release":"x"}}`,
	} {
		if _, ok := session(1, []byte(bad)); ok {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestEnvelopeSessions(t *testing.T) {
	h := newHarness(t)
	body := `{}` + "\n" + `{"type":"session"}` + "\n" + browserStart + "\n" +
		`{"type":"sessions"}` + "\n" + pythonAggregates + "\n" +
		`{"type":"session"}` + "\n" + `{"sid":"x"}` + "\n"
	if w := h.do(post("/api/42/envelope/", fixtureKey, body)); w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if len(h.health.reports) != 4 || h.health.reports[0].Kind != health.Session {
		t.Errorf("reports = %+v", h.health.reports)
	}
}
