package monitor

import (
	"fmt"
	"time"

	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/span"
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

// Event reports the failure as an error event, so it is grouped, alerted on and shown like any
// other. All failures of a monitor in one environment group into one issue.
func (f Failure) Event(eventID string) *event.Event {
	m := f.Monitor
	e := &event.Event{
		EventID:   eventID,
		Timestamp: f.Time.UTC(),
		Source:    event.SourceMonitor,
		Platform:  event.PlatformOther,
		Level:     event.LevelError,
		Logger:    "tracelet.monitor",
		// The title stays the same whatever the failure, so the issue keeps its name; the
		// reason is in the monitor context and tags.
		Message:     fmt.Sprintf("Cron job %s failed", m.Name),
		Transaction: m.Slug,
		Environment: f.Environment,
		Release:     f.Release,
		Fingerprint: event.Values("tracelet.monitor", fmt.Sprint(m.ID), f.Environment),
		Tags: map[string]string{
			"monitor.slug":    m.Slug,
			"monitor.failure": string(f.Status),
		},
		Contexts: map[string]any{"monitor": f.context()},
	}
	e.TraceID, _ = span.TraceID(f.TraceID)
	return e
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
