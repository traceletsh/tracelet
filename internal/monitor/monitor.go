// Package monitor holds cron monitors: their schedules, the runs jobs check in, and how a run
// changes a monitor's state.
package monitor

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"
)

type Status string

const (
	InProgress Status = "in_progress"
	OK         Status = "ok"
	Error      Status = "error"
	// Missed and Timeout are set by Tracelet, never sent by a job.
	Missed  Status = "missed"
	Timeout Status = "timeout"
)

// Finished reports whether a run with this status is over.
func (s Status) Finished() bool { return s != InProgress }

// Failed reports whether a run with this status counts against the monitor.
func (s Status) Failed() bool { return s == Error || s == Missed || s == Timeout }

// State is a monitor's health in one environment.
type State string

const (
	// Pending monitors have not finished a run yet.
	Pending State = "pending"
	Healthy State = "ok"
	Failing State = "failing"
)

const (
	DefaultEnvironment       = "production"
	DefaultTimezone          = "UTC"
	DefaultMargin            = 1
	DefaultMaxRuntime        = 30
	DefaultFailureThreshold  = 1
	DefaultRecoveryThreshold = 1

	MaxSlugLength = 50
	MaxNameLength = 64
	// Margins and runtimes are minutes; a day is plenty for either.
	MaxMinutes   = 24 * 60
	MaxThreshold = 720
)

// Monitor is a job's schedule and the rules its runs are judged by.
type Monitor struct {
	ID        int64
	ProjectID int64
	Slug      string
	Name      string
	// Schedule is nil for a monitor that only records runs and is never missed.
	Schedule *Schedule
	// Margin is how many minutes after the expected time a run may still start.
	Margin int
	// MaxRuntime is how many minutes a run may take before it times out.
	MaxRuntime        int
	FailureThreshold  int
	RecoveryThreshold int
	Muted             bool
	CreatedAt         time.Time
}

// Config is the monitor settings a check-in may carry; nil fields leave a setting as it is.
type Config struct {
	Schedule          *Schedule
	Margin            *int
	MaxRuntime        *int
	FailureThreshold  *int
	RecoveryThreshold *int
}

// New returns a monitor for slug with default settings and config applied.
func New(projectID int64, slug string, config *Config, now time.Time) Monitor {
	m := Monitor{
		ProjectID: projectID, Slug: slug, Name: slug, Margin: DefaultMargin, MaxRuntime: DefaultMaxRuntime,
		FailureThreshold: DefaultFailureThreshold, RecoveryThreshold: DefaultRecoveryThreshold, CreatedAt: now,
	}
	m.Apply(config)
	return m
}

// Apply sets what config carries, ignoring values out of range.
func (m *Monitor) Apply(c *Config) {
	if c == nil {
		return
	}
	if c.Schedule != nil {
		m.Schedule = c.Schedule
	}
	set := func(dst *int, v *int, max int) {
		if v != nil && *v >= 1 && *v <= max {
			*dst = *v
		}
	}
	set(&m.Margin, c.Margin, MaxMinutes)
	set(&m.MaxRuntime, c.MaxRuntime, MaxMinutes)
	set(&m.FailureThreshold, c.FailureThreshold, MaxThreshold)
	set(&m.RecoveryThreshold, c.RecoveryThreshold, MaxThreshold)
}

// CheckIn is what a job reports about one run.
type CheckIn struct {
	// ID ties a run's start to its end; empty when the job reports a finished run only.
	ID   string
	Slug string
	// Name is the slug as the job sent it, such as a Celery Beat entry's name; it names a
	// monitor the check-in creates.
	Name        string
	Status      Status
	Duration    *time.Duration
	Environment string
	Release     string
	TraceID     string
	Config      *Config
	// Time is when the check-in arrived.
	Time time.Time
}

// Slug makes a monitor slug from what a job sent: lower case letters, digits, "-" and "_".
func Slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.TrimRight(b.String(), "-")
	if len(out) > MaxSlugLength {
		out = strings.TrimRight(out[:MaxSlugLength], "-")
	}
	return out
}

// CheckInID normalizes a run ID as SDKs send it, a UUID with or without dashes.
func CheckInID(s string) (string, bool) {
	s = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), "-", ""))
	if len(s) != 32 {
		return "", false
	}
	if _, err := hex.DecodeString(s); err != nil {
		return "", false
	}
	return s, true
}

// NewCheckInID returns an ID for a run the job did not name.
func NewCheckInID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
