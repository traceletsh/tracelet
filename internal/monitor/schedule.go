package monitor

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

const (
	Crontab  = "crontab"
	Interval = "interval"
)

var intervalUnits = map[string]bool{"minute": true, "hour": true, "day": true, "week": true, "month": true, "year": true}

// Schedule says when a job is expected to run: on a crontab, in a timezone, or at an interval
// after its last run.
type Schedule struct {
	Type string
	// Value is the crontab expression, or the interval as a count and unit such as "2 hour".
	Value    string
	Timezone string

	cron     cron.Schedule
	location *time.Location
	every    int
	unit     string
}

var errSchedule = errors.New("invalid schedule")

// ParseCrontab reads a five-field crontab expression, or a shorthand such as "@daily".
func ParseCrontab(expr, timezone string) (*Schedule, error) {
	expr = strings.Join(strings.Fields(expr), " ")
	if strings.HasPrefix(strings.ToUpper(expr), "CRON_TZ=") || strings.HasPrefix(strings.ToUpper(expr), "TZ=") {
		return nil, fmt.Errorf("%w: set the timezone apart", errSchedule)
	}
	c, err := cron.ParseStandard(expr)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errSchedule, err)
	}
	loc, tz, err := location(timezone)
	if err != nil {
		return nil, err
	}
	return &Schedule{Type: Crontab, Value: expr, Timezone: tz, cron: c, location: loc}, nil
}

// ParseInterval reads an interval of every units, such as 2 and "hour".
func ParseInterval(every int, unit, timezone string) (*Schedule, error) {
	unit = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(unit)), "s")
	if every < 1 || every > 1000 || !intervalUnits[unit] {
		return nil, fmt.Errorf("%w: interval must be 1 to 1000 minutes, hours, days, weeks, months or years", errSchedule)
	}
	loc, tz, err := location(timezone)
	if err != nil {
		return nil, err
	}
	return &Schedule{
		Type: Interval, Value: strconv.Itoa(every) + " " + unit, Timezone: tz, location: loc, every: every, unit: unit,
	}, nil
}

// ParseSchedule reads a stored schedule.
func ParseSchedule(typ, value, timezone string) (*Schedule, error) {
	switch typ {
	case Crontab:
		return ParseCrontab(value, timezone)
	case Interval:
		every, unit, _ := strings.Cut(value, " ")
		n, err := strconv.Atoi(every)
		if err != nil {
			return nil, errSchedule
		}
		return ParseInterval(n, unit, timezone)
	}
	return nil, errSchedule
}

func location(timezone string) (*time.Location, string, error) {
	if timezone == "" {
		timezone = DefaultTimezone
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil || timezone == "Local" {
		return nil, "", fmt.Errorf("%w: unknown timezone %q", errSchedule, timezone)
	}
	return loc, timezone, nil
}

// Next is when the next run is expected after a run at t: the next crontab tick, or t plus the
// interval.
func (s *Schedule) Next(t time.Time) time.Time {
	if s.cron != nil {
		return s.cron.Next(t.In(s.location)).UTC()
	}
	t = t.In(s.location)
	switch s.unit {
	case "minute":
		t = t.Add(time.Duration(s.every) * time.Minute)
	case "hour":
		t = t.Add(time.Duration(s.every) * time.Hour)
	case "day":
		t = t.AddDate(0, 0, s.every)
	case "week":
		t = t.AddDate(0, 0, 7*s.every)
	case "month":
		t = t.AddDate(0, s.every, 0)
	case "year":
		t = t.AddDate(s.every, 0, 0)
	}
	return t.UTC()
}

// NextAfter is the first expected run later than now, counting from an expected run that was
// missed; missing several runs in a row counts once.
func (s *Schedule) NextAfter(expected, now time.Time) time.Time {
	next := s.Next(expected)
	if s.cron != nil {
		if !next.After(now) {
			next = s.Next(now)
		}
		return next
	}
	for i := 0; !next.After(now) && i < 100_000; i++ {
		next = s.Next(next)
	}
	return next
}
