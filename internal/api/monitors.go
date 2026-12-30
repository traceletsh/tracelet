package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/store"
)

const (
	// monitorRecentRuns is how many runs each list row shows as a timeline.
	monitorRecentRuns = 30
	monitorRunsPage   = 50
)

type scheduleJSON struct {
	Type     string `json:"type"`
	Crontab  string `json:"crontab,omitempty"`
	Every    int    `json:"every,omitempty"`
	Unit     string `json:"unit,omitempty"`
	Timezone string `json:"timezone"`
}

type monitorJSON struct {
	ID                int64            `json:"id"`
	Slug              string           `json:"slug"`
	Name              string           `json:"name"`
	Project           issueProjectJSON `json:"project"`
	Schedule          *scheduleJSON    `json:"schedule"`
	Margin            int              `json:"margin"`
	MaxRuntime        int              `json:"max_runtime"`
	FailureThreshold  int              `json:"failure_threshold"`
	RecoveryThreshold int              `json:"recovery_threshold"`
	Muted             bool             `json:"muted"`
	CreatedAt         time.Time        `json:"created_at"`
}

type runJSON struct {
	ID          int64          `json:"id"`
	CheckInID   string         `json:"check_in_id"`
	Environment string         `json:"environment"`
	Status      monitor.Status `json:"status"`
	StartedAt   time.Time      `json:"started_at"`
	FinishedAt  *time.Time     `json:"finished_at"`
	DurationMS  *int64         `json:"duration_ms"`
	ExpectedAt  *time.Time     `json:"expected_at"`
	Release     *string        `json:"release"`
	TraceID     *string        `json:"trace_id"`
}

type monitorEnvironmentJSON struct {
	Environment    string        `json:"environment"`
	State          monitor.State `json:"state"`
	LastCheckInAt  *time.Time    `json:"last_check_in_at"`
	NextExpectedAt *time.Time    `json:"next_expected_at"`
}

type monitorRowJSON struct {
	monitorJSON
	// Environment is null for a monitor that has not run yet.
	Environment *monitorEnvironmentJSON `json:"environment"`
	Recent      []runJSON               `json:"recent"`
}

type monitorDetailJSON struct {
	monitorJSON
	Environments []monitorEnvironmentJSON `json:"environments"`
}

func scheduleOut(s *monitor.Schedule) *scheduleJSON {
	if s == nil {
		return nil
	}
	out := &scheduleJSON{Type: s.Type, Timezone: s.Timezone}
	if s.Type == monitor.Crontab {
		out.Crontab = s.Value
		return out
	}
	every, unit, _ := strings.Cut(s.Value, " ")
	out.Every, _ = strconv.Atoi(every)
	out.Unit = unit
	return out
}

func monitorOut(m monitor.Monitor, p store.Project) monitorJSON {
	return monitorJSON{
		ID: m.ID, Slug: m.Slug, Name: m.Name, Schedule: scheduleOut(m.Schedule),
		Project: issueProjectJSON{ID: p.ID, Slug: p.Slug, Name: p.Name, Platform: p.Platform},
		Margin:  m.Margin, MaxRuntime: m.MaxRuntime, FailureThreshold: m.FailureThreshold,
		RecoveryThreshold: m.RecoveryThreshold, Muted: m.Muted, CreatedAt: m.CreatedAt,
	}
}

func environmentOut(r store.MonitorRow) monitorEnvironmentJSON {
	return monitorEnvironmentJSON{
		Environment: r.Environment, State: r.State,
		LastCheckInAt: millisOut(r.LastCheckIn), NextExpectedAt: millisOut(r.NextExpect),
	}
}

func runOut(r store.Run) runJSON {
	var duration *int64
	if r.DurationMS.Valid {
		duration = &r.DurationMS.Int64
	}
	return runJSON{
		ID: r.ID, CheckInID: r.CheckInID, Environment: r.Environment, Status: r.Status,
		StartedAt: time.UnixMilli(r.StartedAt).UTC(), FinishedAt: millisOut(r.FinishedAt), DurationMS: duration,
		ExpectedAt: millisOut(r.ExpectedAt), Release: optional(r.Release), TraceID: optional(r.TraceID),
	}
}

func millisOut(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := time.UnixMilli(v.Int64).UTC()
	return &t
}

func (a *API) listMonitors(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	params := r.URL.Query()
	f := fieldErrors{}
	projects, ids, err := a.projectsNamed(r, m, params["project"], f)
	if err != nil {
		return err
	}
	envs := scopeValues(params["environment"], "environment", f)
	if err := f.err(); err != nil {
		return err
	}
	byID := map[int64]store.Project{}
	for _, p := range projects {
		byID[p.ID] = p
		if len(params["project"]) == 0 {
			ids = append(ids, p.ID)
		}
	}
	rows, err := a.store.ListMonitors(r.Context(), store.MonitorFilter{ProjectIDs: ids, Environments: envs, Recent: monitorRecentRuns})
	if err != nil {
		return err
	}
	out := make([]monitorRowJSON, 0, len(rows))
	for _, row := range rows {
		j := monitorRowJSON{monitorJSON: monitorOut(row.Monitor, byID[row.Monitor.ProjectID]), Recent: []runJSON{}}
		if row.Environment != "" {
			env := environmentOut(row)
			j.Environment = &env
		}
		for _, run := range row.Recent {
			j.Recent = append(j.Recent, runOut(run))
		}
		out = append(out, j)
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// orgMonitor loads a monitor of one of the organization's projects.
func (a *API) orgMonitor(r *http.Request, m store.Membership) (monitor.Monitor, store.Project, []store.MonitorRow, error) {
	id, err := pathID(r, "monitor")
	if err != nil {
		return monitor.Monitor{}, store.Project{}, nil, err
	}
	projects, err := a.store.Projects(r.Context(), m.ID)
	if err != nil {
		return monitor.Monitor{}, store.Project{}, nil, err
	}
	ids := make([]int64, 0, len(projects))
	for _, p := range projects {
		ids = append(ids, p.ID)
	}
	mon, envs, err := a.store.GetMonitor(r.Context(), ids, id)
	if errors.Is(err, store.ErrNotFound) {
		return mon, store.Project{}, nil, errNotFound
	}
	if err != nil {
		return mon, store.Project{}, nil, err
	}
	for _, p := range projects {
		if p.ID == mon.ProjectID {
			return mon, p, envs, nil
		}
	}
	return mon, store.Project{}, nil, errNotFound
}

func (a *API) getMonitor(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	mon, p, envs, err := a.orgMonitor(r, m)
	if err != nil {
		return err
	}
	out := monitorDetailJSON{monitorJSON: monitorOut(mon, p), Environments: []monitorEnvironmentJSON{}}
	for _, e := range envs {
		out.Environments = append(out.Environments, environmentOut(e))
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

type runPageJSON struct {
	Runs       []runJSON `json:"runs"`
	NextCursor *string   `json:"next_cursor"`
}

func (a *API) listMonitorRuns(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	mon, _, _, err := a.orgMonitor(r, m)
	if err != nil {
		return err
	}
	params := r.URL.Query()
	env := params.Get("environment")
	if env == "" {
		env = monitor.DefaultEnvironment
	}
	var before int64
	if c := params.Get("cursor"); c != "" {
		if before, err = strconv.ParseInt(c, 10, 64); err != nil || before < 1 {
			return invalid(fieldErrors{"cursor": "This page no longer exists; start from the first page."})
		}
	}
	runs, next, err := a.store.MonitorRuns(r.Context(), mon.ID, env, before, monitorRunsPage)
	if err != nil {
		return err
	}
	out := runPageJSON{Runs: make([]runJSON, 0, len(runs))}
	for _, run := range runs {
		out.Runs = append(out.Runs, runOut(run))
	}
	if next > 0 {
		c := strconv.FormatInt(next, 10)
		out.NextCursor = &c
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (a *API) deleteMonitor(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	mon, _, _, err := a.orgMonitor(r, m)
	if err != nil {
		return err
	}
	if err := a.store.DeleteMonitor(r.Context(), mon.ID); errors.Is(err, store.ErrNotFound) {
		return errNotFound
	} else if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
