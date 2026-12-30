package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/store"
)

type scheduleInput struct {
	Type     string `json:"type"`
	Crontab  string `json:"crontab"`
	Every    int    `json:"every"`
	Unit     string `json:"unit"`
	Timezone string `json:"timezone"`
}

type monitorInput struct {
	Project  string         `json:"project"`
	Slug     string         `json:"slug"`
	Name     *string        `json:"name"`
	Schedule *scheduleInput `json:"schedule"`
	// ClearSchedule stops expecting runs: the monitor only records those that check in.
	ClearSchedule     bool  `json:"clear_schedule"`
	Margin            *int  `json:"margin"`
	MaxRuntime        *int  `json:"max_runtime"`
	FailureThreshold  *int  `json:"failure_threshold"`
	RecoveryThreshold *int  `json:"recovery_threshold"`
	Muted             *bool `json:"muted"`
}

func (in monitorInput) settings() bool {
	return in.Name != nil || in.Schedule != nil || in.ClearSchedule || in.Margin != nil || in.MaxRuntime != nil ||
		in.FailureThreshold != nil || in.RecoveryThreshold != nil
}

// apply checks the input and sets it on m.
func (in monitorInput) apply(m *monitor.Monitor, f fieldErrors) {
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		switch n := len([]rune(name)); {
		case n == 0:
			f["name"] = "Enter a name."
		case n > monitor.MaxNameLength:
			f["name"] = "Must be at most " + strconv.Itoa(monitor.MaxNameLength) + " characters."
		}
		m.Name = name
	}
	if in.ClearSchedule {
		m.Schedule = nil
	}
	if s := in.Schedule; s != nil {
		var (
			parsed *monitor.Schedule
			err    error
		)
		switch s.Type {
		case monitor.Crontab:
			parsed, err = monitor.ParseCrontab(s.Crontab, s.Timezone)
		case monitor.Interval:
			parsed, err = monitor.ParseInterval(s.Every, s.Unit, s.Timezone)
		default:
			err = errors.New("type")
		}
		if err != nil {
			f["schedule"] = scheduleError(s, err)
		}
		m.Schedule = parsed
	}
	number := func(field string, v *int, dst *int, max int, what string) {
		if v == nil {
			return
		}
		if *v < 1 || *v > max {
			f[field] = "Must be " + what + " from 1 to " + strconv.Itoa(max) + "."
			return
		}
		*dst = *v
	}
	number("margin", in.Margin, &m.Margin, monitor.MaxMinutes, "minutes")
	number("max_runtime", in.MaxRuntime, &m.MaxRuntime, monitor.MaxMinutes, "minutes")
	number("failure_threshold", in.FailureThreshold, &m.FailureThreshold, monitor.MaxThreshold, "a number of runs")
	number("recovery_threshold", in.RecoveryThreshold, &m.RecoveryThreshold, monitor.MaxThreshold, "a number of runs")
	if in.Muted != nil {
		m.Muted = *in.Muted
	}
}

func scheduleError(s *scheduleInput, err error) string {
	switch {
	case s.Type != monitor.Crontab && s.Type != monitor.Interval:
		return "Choose a crontab or an interval."
	case strings.Contains(err.Error(), "timezone"):
		return "Unknown timezone."
	case s.Type == monitor.Crontab:
		return "Not a crontab expression, such as 0 3 * * *."
	}
	return "Every must be 1 to 1000 minutes, hours, days, weeks, months or years."
}

func (a *API) createMonitor(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	var in monitorInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	f := fieldErrors{}
	projects, ids, err := a.projectsNamed(r, m, []string{in.Project}, f)
	if err != nil {
		return err
	}
	if in.Name == nil {
		empty := ""
		in.Name = &empty
	}
	slug := monitor.Slug(in.Slug)
	if strings.TrimSpace(in.Slug) == "" {
		slug = monitor.Slug(*in.Name)
	}
	if slug == "" {
		f["slug"] = "Use letters, digits, - or _."
	}
	mon := monitor.New(0, slug, nil, a.now())
	in.apply(&mon, f)
	if err := f.err(); err != nil {
		return err
	}
	mon.ProjectID = ids[0]
	err = a.store.CreateMonitor(r.Context(), &mon)
	if errors.Is(err, store.ErrConflict) {
		return invalid(fieldErrors{"slug": "The project already has a monitor with this slug."})
	}
	if err != nil {
		return err
	}
	var project store.Project
	for _, p := range projects {
		if p.ID == mon.ProjectID {
			project = p
		}
	}
	writeJSON(w, http.StatusCreated, monitorOut(mon, project))
	return nil
}

// updateMonitor edits a monitor. Members may mute and unmute; settings are for owners and
// admins. A job's own monitor_config still overrides what is set here on its next check-in.
func (a *API) updateMonitor(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	mon, p, _, err := a.orgMonitor(r, m)
	if err != nil {
		return err
	}
	var in monitorInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if in.settings() && !canManage(m.Role) {
		return errForbidden
	}
	f := fieldErrors{}
	in.apply(&mon, f)
	if err := f.err(); err != nil {
		return err
	}
	if err := a.store.UpdateMonitor(r.Context(), mon); errors.Is(err, store.ErrNotFound) {
		return errNotFound
	} else if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, monitorOut(mon, p))
	return nil
}
