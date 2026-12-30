package monitor

import (
	"encoding/json"
	"fmt"
	"time"
)

// Health is a monitor's state in one environment, as runs finish.
type Health struct {
	State State
	// Failures and OKs count the latest runs in a row that failed or succeeded.
	Failures int
	OKs      int
}

// Finish counts a finished run. It reports raise when the run should be reported as an issue:
// once failures reach the monitor's threshold, and for every failure after that until the
// monitor recovers.
func (m Monitor) Finish(h Health, status Status) (next Health, raise bool) {
	if h.State == "" {
		h.State = Pending
	}
	switch {
	case status.Failed():
		h.Failures++
		h.OKs = 0
		if h.State == Failing || h.Failures >= m.FailureThreshold {
			h.State = Failing
			raise = !m.Muted
		}
	case status == OK:
		h.OKs++
		h.Failures = 0
		if h.State != Failing || h.OKs >= m.RecoveryThreshold {
			h.State = Healthy
		}
	}
	return h, raise
}

// Failure describes a failed run for the issue it is reported in.
type Failure struct {
	Monitor     Monitor
	Environment string
	Status      Status
	Release     string
	TraceID     string
	// Time is when the run failed: when it ended, timed out, or was expected.
	Time time.Time
}

// Event encodes the failure as a Sentry event, so it is grouped, alerted on and shown like any
// error. All failures of a monitor in one environment group into one issue.
func (f Failure) Event(eventID string) ([]byte, error) {
	m := f.Monitor
	e := map[string]any{
		"event_id":  eventID,
		"timestamp": f.Time.UTC().Format(time.RFC3339Nano),
		"level":     "error",
		"platform":  "other",
		"logger":    "tracelet.monitor",
		// The title stays the same whatever the failure, so the issue keeps its name; the
		// reason is in the monitor context and tags.
		"message":     fmt.Sprintf("Cron job %s failed", m.Name),
		"transaction": m.Slug,
		"environment": f.Environment,
		"fingerprint": []string{"tracelet.monitor", fmt.Sprint(m.ID), f.Environment},
		"tags": map[string]string{
			"monitor.slug":    m.Slug,
			"monitor.failure": string(f.Status),
		},
		"contexts": map[string]any{
			"monitor": f.context(),
		},
	}
	if f.Release != "" {
		e["release"] = f.Release
	}
	if f.TraceID != "" {
		e["contexts"].(map[string]any)["trace"] = map[string]string{"trace_id": f.TraceID}
	}
	return json.Marshal(e)
}

func (f Failure) reason() string {
	switch f.Status {
	case Missed:
		return "No run started by " + f.Time.UTC().Format("2006-01-02 15:04") + " UTC"
	case Timeout:
		return fmt.Sprintf("The run took longer than %d minutes", f.Monitor.MaxRuntime)
	}
	return "The job reported an error"
}

func (f Failure) context() map[string]any {
	m := f.Monitor
	c := map[string]any{
		"failure":     f.reason(),
		"slug":        m.Slug,
		"margin":      m.Margin,
		"max_runtime": m.MaxRuntime,
	}
	if m.Schedule != nil {
		c["schedule"] = m.Schedule.Value
		c["schedule_type"] = m.Schedule.Type
		c["timezone"] = m.Schedule.Timezone
	}
	return c
}
