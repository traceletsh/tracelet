package sentry

import (
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/span"
)

// Environments and releases are cut as on events, so check-ins and errors of a run match.
const (
	maxEnvironmentLength = 64
	maxReleaseLength     = maxShortLength
)

var errCheckIn = errors.New("invalid check-in")

type rawCheckIn struct {
	CheckInID     string          `json:"check_in_id"`
	MonitorSlug   string          `json:"monitor_slug"`
	Status        string          `json:"status"`
	Duration      *float64        `json:"duration"`
	Environment   string          `json:"environment"`
	Release       string          `json:"release"`
	MonitorConfig json.RawMessage `json:"monitor_config"`
	Contexts      struct {
		Trace struct {
			TraceID string `json:"trace_id"`
		} `json:"trace"`
	} `json:"contexts"`
}

type rawMonitorConfig struct {
	Schedule *struct {
		Type  string          `json:"type"`
		Value json.RawMessage `json:"value"`
		Unit  string          `json:"unit"`
	} `json:"schedule"`
	CheckinMargin         *float64 `json:"checkin_margin"`
	MaxRuntime            *float64 `json:"max_runtime"`
	Timezone              string   `json:"timezone"`
	FailureIssueThreshold *float64 `json:"failure_issue_threshold"`
	RecoveryThreshold     *float64 `json:"recovery_threshold"`
}

// checkIn reads a check_in item. durationUnit is a second for SDKs and a millisecond for the
// HTTP API, as in Sentry.
func checkIn(payload []byte, received time.Time, durationUnit time.Duration) (monitor.CheckIn, error) {
	var raw rawCheckIn
	if err := json.Unmarshal(payload, &raw); err != nil {
		return monitor.CheckIn{}, errCheckIn
	}
	return raw.convert(received, durationUnit)
}

func (raw rawCheckIn) convert(received time.Time, durationUnit time.Duration) (monitor.CheckIn, error) {
	c := monitor.CheckIn{
		Slug:        monitor.Slug(raw.MonitorSlug),
		Name:        truncate(strings.TrimSpace(raw.MonitorSlug), monitor.MaxNameLength),
		Status:      monitor.Status(strings.ToLower(strings.TrimSpace(raw.Status))),
		Environment: truncate(strings.TrimSpace(raw.Environment), maxEnvironmentLength),
		Release:     truncate(strings.TrimSpace(raw.Release), maxReleaseLength),
		Time:        received,
	}
	if c.Slug == "" {
		return c, errCheckIn
	}
	switch c.Status {
	case monitor.InProgress, monitor.OK, monitor.Error:
	default:
		return c, errCheckIn
	}
	if c.Environment == "" {
		c.Environment = monitor.DefaultEnvironment
	}
	if raw.CheckInID != "" {
		id, ok := monitor.CheckInID(raw.CheckInID)
		if !ok {
			return c, errCheckIn
		}
		c.ID = id
	}
	if d := raw.Duration; d != nil && c.Status.Finished() && *d >= 0 && *d < float64(366*24*time.Hour/durationUnit) {
		v := time.Duration(*d * float64(durationUnit))
		c.Duration = &v
	}
	if id, ok := span.TraceID(raw.Contexts.Trace.TraceID); ok {
		c.TraceID = id
	}
	c.Config = monitorConfig(raw.MonitorConfig)
	return c, nil
}

// Celery Beat writes a crontab field given as a Python list or set as such, like
// "[0, 30] * * * *".
var pythonLists = regexp.MustCompile(`[\[{][^\]}]*[\]}]`)

func pythonList(field string) string {
	return strings.NewReplacer(" ", "", "[", "", "]", "", "{", "", "}", "").Replace(field)
}

// monitorConfig reads the settings a check-in carries. A schedule that does not parse is left
// out rather than failing the check-in, so the run is still recorded.
func monitorConfig(raw json.RawMessage) *monitor.Config {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var rc rawMonitorConfig
	if json.Unmarshal(raw, &rc) != nil {
		return nil
	}
	c := &monitor.Config{
		Margin:            minutes(rc.CheckinMargin),
		MaxRuntime:        minutes(rc.MaxRuntime),
		FailureThreshold:  minutes(rc.FailureIssueThreshold),
		RecoveryThreshold: minutes(rc.RecoveryThreshold),
	}
	if s := rc.Schedule; s != nil {
		switch s.Type {
		case monitor.Crontab:
			var expr string
			if json.Unmarshal(s.Value, &expr) == nil {
				c.Schedule, _ = monitor.ParseCrontab(pythonLists.ReplaceAllStringFunc(expr, pythonList), rc.Timezone)
			}
		case monitor.Interval:
			var n float64
			if json.Unmarshal(s.Value, &n) == nil && n == math.Trunc(n) {
				c.Schedule, _ = monitor.ParseInterval(int(n), s.Unit, rc.Timezone)
			}
		}
	}
	return c
}

// minutes reads a whole number setting; out of range values are dropped by the monitor.
func minutes(v *float64) *int {
	if v == nil || *v != math.Trunc(*v) || *v < 0 || *v > math.MaxInt32 {
		return nil
	}
	n := int(*v)
	return &n
}
