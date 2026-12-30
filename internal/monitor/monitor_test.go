package monitor

import (
	"encoding/json"
	"testing"
	"time"
)

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestCrontab(t *testing.T) {
	s, err := ParseCrontab("*/5  * * * *", "")
	if err != nil {
		t.Fatal(err)
	}
	if s.Value != "*/5 * * * *" || s.Timezone != "UTC" {
		t.Errorf("parsed %+v", s)
	}
	if got := s.Next(at("2026-12-30T10:02:00Z")); !got.Equal(at("2026-12-30T10:05:00Z")) {
		t.Errorf("next = %v", got)
	}

	// 03:00 in Amsterdam is 02:00 UTC in winter.
	tz, err := ParseCrontab("0 3 * * *", "Europe/Amsterdam")
	if err != nil {
		t.Fatal(err)
	}
	if got := tz.Next(at("2026-12-30T10:00:00Z")); !got.Equal(at("2026-12-31T02:00:00Z")) {
		t.Errorf("next in timezone = %v", got)
	}
	if got := tz.Next(at("2026-07-01T10:00:00Z")); !got.Equal(at("2026-07-02T01:00:00Z")) {
		t.Errorf("next in summer = %v", got)
	}

	daily, err := ParseCrontab("@daily", "UTC")
	if err != nil || !daily.Next(at("2026-12-30T10:00:00Z")).Equal(at("2026-12-31T00:00:00Z")) {
		t.Errorf("@daily: %v", err)
	}

	for _, bad := range []string{"", "* * *", "61 * * * *", "CRON_TZ=UTC * * * * *"} {
		if _, err := ParseCrontab(bad, "UTC"); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	if _, err := ParseCrontab("* * * * *", "Mars/Olympus"); err == nil {
		t.Error("unknown timezone parsed")
	}
}

func TestInterval(t *testing.T) {
	s, err := ParseInterval(2, "Hours", "")
	if err != nil {
		t.Fatal(err)
	}
	if s.Value != "2 hour" {
		t.Errorf("value = %q", s.Value)
	}
	if got := s.Next(at("2026-12-30T10:00:00Z")); !got.Equal(at("2026-12-30T12:00:00Z")) {
		t.Errorf("next = %v", got)
	}
	month, _ := ParseInterval(1, "month", "UTC")
	if got := month.Next(at("2026-01-15T10:00:00Z")); !got.Equal(at("2026-02-15T10:00:00Z")) {
		t.Errorf("month = %v", got)
	}
	stored, err := ParseSchedule(Interval, "2 hour", "UTC")
	if err != nil || stored.Value != "2 hour" {
		t.Errorf("stored = %+v, %v", stored, err)
	}
	for _, c := range []struct {
		n    int
		unit string
	}{{0, "hour"}, {1001, "hour"}, {1, "fortnight"}} {
		if _, err := ParseInterval(c.n, c.unit, "UTC"); err == nil {
			t.Errorf("%d %s parsed", c.n, c.unit)
		}
	}
}

func TestNextAfter(t *testing.T) {
	every10, _ := ParseInterval(10, "minute", "UTC")
	// Three runs missed in a row: the next one expected is the first after now.
	got := every10.NextAfter(at("2026-12-30T10:00:00Z"), at("2026-12-30T10:31:00Z"))
	if !got.Equal(at("2026-12-30T10:40:00Z")) {
		t.Errorf("interval next = %v", got)
	}
	hourly, _ := ParseCrontab("0 * * * *", "UTC")
	got = hourly.NextAfter(at("2026-12-30T10:00:00Z"), at("2026-12-30T12:30:00Z"))
	if !got.Equal(at("2026-12-30T13:00:00Z")) {
		t.Errorf("crontab next = %v", got)
	}
}

func TestFinish(t *testing.T) {
	m := New(1, "nightly", &Config{FailureThreshold: ptr(2), RecoveryThreshold: ptr(2)}, time.Now())
	h := Health{}
	steps := []struct {
		status Status
		state  State
		raise  bool
	}{
		{OK, Healthy, false},
		{Error, Healthy, false},
		{Missed, Failing, true},
		{Timeout, Failing, true},
		{OK, Failing, false},
		{Error, Failing, true},
		{OK, Failing, false},
		{OK, Healthy, false},
	}
	for i, s := range steps {
		var raise bool
		h, raise = m.Finish(h, s.status)
		if h.State != s.state || raise != s.raise {
			t.Fatalf("step %d (%s): state %s raise %v, want %s %v", i, s.status, h.State, raise, s.state, s.raise)
		}
	}

	m.Muted = true
	if _, raise := m.Finish(Health{State: Failing}, Error); raise {
		t.Error("muted monitor raised an issue")
	}
}

func TestApplyIgnoresOutOfRange(t *testing.T) {
	m := New(1, "job", &Config{Margin: ptr(0), MaxRuntime: ptr(MaxMinutes + 1), FailureThreshold: ptr(3)}, time.Now())
	if m.Margin != DefaultMargin || m.MaxRuntime != DefaultMaxRuntime || m.FailureThreshold != 3 {
		t.Errorf("monitor = %+v", m)
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"nightly-report":        "nightly-report",
		"  Nightly Report!! ":   "nightly-report",
		"sync_invoices":         "sync_invoices",
		"Ünïcode jobs / weekly": "n-code-jobs-weekly",
		"---":                   "",
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
	long := Slug("a-very-long-monitor-name-that-keeps-going-and-going-past-fifty")
	if len(long) > MaxSlugLength || long[len(long)-1] == '-' {
		t.Errorf("long slug = %q", long)
	}
}

func TestCheckInID(t *testing.T) {
	id, ok := CheckInID("41BD885E-5F66-41CE-9C89-E3A6138EF729")
	if !ok || id != "41bd885e5f6641ce9c89e3a6138ef729" {
		t.Errorf("id = %q %v", id, ok)
	}
	if _, ok := CheckInID("latest"); ok {
		t.Error("latest accepted as an id")
	}
	if a, b := NewCheckInID(), NewCheckInID(); a == b || len(a) != 32 {
		t.Errorf("new ids %q %q", a, b)
	}
}

func TestFailureEvent(t *testing.T) {
	s, _ := ParseCrontab("0 3 * * *", "UTC")
	m := Monitor{ID: 7, Slug: "backup-db", Name: "Backup DB", Schedule: s, Margin: 5, MaxRuntime: 30}
	raw, err := Failure{
		Monitor: m, Environment: "production", Status: Missed, Release: "worker@1.0", TraceID: "abc",
		Time: at("2026-12-30T03:05:00Z"),
	}.Event("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	var e struct {
		Message     string            `json:"message"`
		Level       string            `json:"level"`
		Fingerprint []string          `json:"fingerprint"`
		Tags        map[string]string `json:"tags"`
		Release     string            `json:"release"`
		Contexts    struct {
			Monitor map[string]any    `json:"monitor"`
			Trace   map[string]string `json:"trace"`
		} `json:"contexts"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		t.Fatal(err)
	}
	if e.Message != "Cron job Backup DB failed" || e.Contexts.Monitor["failure"] != "No run started by 2026-12-30 03:05 UTC" || e.Level != "error" || e.Release != "worker@1.0" {
		t.Errorf("event = %+v", e)
	}
	if len(e.Fingerprint) != 3 || e.Fingerprint[1] != "7" || e.Fingerprint[2] != "production" {
		t.Errorf("fingerprint = %v", e.Fingerprint)
	}
	if e.Tags["monitor.failure"] != "missed" || e.Contexts.Monitor["schedule"] != "0 3 * * *" || e.Contexts.Trace["trace_id"] != "abc" {
		t.Errorf("tags %v, contexts %+v", e.Tags, e.Contexts)
	}
}

func ptr(n int) *int { return &n }
