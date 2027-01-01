package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/store"
	"github.com/traceletsh/tracelet/internal/uptime"
)

const (
	// uptimeRecentResults is how many results each list row shows as a timeline.
	uptimeRecentResults = 30
	uptimeResultsPage   = 20
)

type uptimePeriod struct {
	name   string
	length time.Duration
	bucket time.Duration
}

// uptimePeriods are the times uptime is shown over.
var uptimePeriods = []uptimePeriod{
	{"24h", 24 * time.Hour, 10 * time.Minute},
	{"7d", 7 * 24 * time.Hour, time.Hour},
	{"30d", 30 * 24 * time.Hour, 6 * time.Hour},
}

// chartPeriods are the times the response chart can show, with the bucket size of each.
var chartPeriods = append([]uptimePeriod{
	{"6h", 6 * time.Hour, 5 * time.Minute},
}, uptimePeriods...)

type uptimeCheckJSON struct {
	ID                int64            `json:"id"`
	Name              string           `json:"name"`
	Project           issueProjectJSON `json:"project"`
	URL               string           `json:"url"`
	Method            string           `json:"method"`
	Interval          int              `json:"interval"`
	Timeout           int              `json:"timeout"`
	ExpectedStatus    string           `json:"expected_status"`
	BodyContains      string           `json:"body_contains"`
	Environment       string           `json:"environment"`
	TraceRequests     bool             `json:"trace_requests"`
	FailureThreshold  int              `json:"failure_threshold"`
	RecoveryThreshold int              `json:"recovery_threshold"`
	Muted             bool             `json:"muted"`
	Paused            bool             `json:"paused"`
	CreatedAt         time.Time        `json:"created_at"`
	State             monitor.State    `json:"state"`
	// Since is when the check's latest run of failures or successes began.
	Since         *time.Time `json:"since"`
	LastCheckedAt *time.Time `json:"last_checked_at"`
	NextCheckAt   *time.Time `json:"next_check_at"`
	CertExpiresAt *time.Time `json:"cert_expires_at"`
}

type uptimeResultJSON struct {
	ID         int64     `json:"id"`
	CheckedAt  time.Time `json:"checked_at"`
	OK         bool      `json:"ok"`
	StatusCode *int64    `json:"status_code"`
	DurationMS int64     `json:"duration_ms"`
	Reason     *string   `json:"reason"`
	Detail     *string   `json:"detail"`
	TraceID    *string   `json:"trace_id"`
}

type uptimeCountJSON struct {
	// Uptime is the percentage of checks that passed, null without any.
	Uptime   *float64 `json:"uptime"`
	Checks   int64    `json:"checks"`
	Failures int64    `json:"failures"`
	AvgMS    *int64   `json:"avg_ms"`
}

type uptimeRowJSON struct {
	uptimeCheckJSON
	Periods map[string]uptimeCountJSON `json:"periods"`
	Recent  []uptimeResultJSON         `json:"recent"`
}

func uptimeCheckOut(row store.UptimeRow, p store.Project) uptimeCheckJSON {
	c, st := row.Check, row.State
	out := uptimeCheckJSON{
		ID: c.ID, Name: c.Name, URL: c.URL, Method: c.Method,
		Project:  issueProjectJSON{ID: p.ID, Slug: p.Slug, Name: p.Name, Platform: p.Platform},
		Interval: int(c.Interval / time.Second), Timeout: int(c.Timeout / time.Second),
		ExpectedStatus: c.Statuses.String(), BodyContains: c.BodyContains, Environment: c.Environment,
		TraceRequests: c.TraceRequests, FailureThreshold: c.FailureThreshold, RecoveryThreshold: c.RecoveryThreshold,
		Muted: c.Muted, Paused: c.Paused, CreatedAt: c.CreatedAt, State: st.State,
		Since: millisOut(st.Since), LastCheckedAt: millisOut(st.LastCheckedAt), CertExpiresAt: millisOut(st.CertExpiresAt),
	}
	if !c.Paused {
		out.NextCheckAt = millisOut(sql.NullInt64{Int64: st.NextRunAt, Valid: true})
	}
	return out
}

func uptimeResultOut(r store.UptimeResult) uptimeResultJSON {
	out := uptimeResultJSON{
		ID: r.ID, CheckedAt: time.UnixMilli(r.CheckedAt).UTC(), OK: r.OK, DurationMS: r.DurationMS,
		Reason: optional(r.Reason), Detail: optional(r.Detail), TraceID: optional(r.TraceID),
	}
	if r.StatusCode.Valid {
		out.StatusCode = &r.StatusCode.Int64
	}
	return out
}

func uptimeCountOut(c store.UptimeCount) uptimeCountJSON {
	out := uptimeCountJSON{Checks: c.Checks, Failures: c.Failures}
	if c.Checks > 0 {
		pct := float64(c.Checks-c.Failures) / float64(c.Checks) * 100
		out.Uptime = &pct
	}
	if c.Checks > c.Failures {
		avg := c.AvgMS()
		out.AvgMS = &avg
	}
	return out
}

// uptimePeriodCounts counts the results of checks over each period.
func (a *API) uptimePeriodCounts(r *http.Request, ids []int64) (map[int64]map[string]uptimeCountJSON, error) {
	out := map[int64]map[string]uptimeCountJSON{}
	for _, id := range ids {
		out[id] = map[string]uptimeCountJSON{}
	}
	for _, p := range uptimePeriods {
		counts, err := a.store.UptimeCounts(r.Context(), ids, a.now().Add(-p.length))
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			out[id][p.name] = uptimeCountOut(counts[id])
		}
	}
	return out, nil
}

func (a *API) listUptimeChecks(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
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
	rows, err := a.store.ListUptimeChecks(r.Context(), store.UptimeFilter{ProjectIDs: ids, Environments: envs, Recent: uptimeRecentResults})
	if err != nil {
		return err
	}
	checkIDs := make([]int64, 0, len(rows))
	for _, row := range rows {
		checkIDs = append(checkIDs, row.Check.ID)
	}
	counts, err := a.uptimePeriodCounts(r, checkIDs)
	if err != nil {
		return err
	}
	out := make([]uptimeRowJSON, 0, len(rows))
	for _, row := range rows {
		j := uptimeRowJSON{
			uptimeCheckJSON: uptimeCheckOut(row, byID[row.Check.ProjectID]),
			Periods:         counts[row.Check.ID], Recent: make([]uptimeResultJSON, 0, len(row.Recent)),
		}
		for _, res := range row.Recent {
			j.Recent = append(j.Recent, uptimeResultOut(res))
		}
		out = append(out, j)
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// orgUptimeCheck loads a check of one of the organization's projects.
func (a *API) orgUptimeCheck(r *http.Request, m store.Membership) (store.UptimeRow, store.Project, error) {
	id, err := pathID(r, "check")
	if err != nil {
		return store.UptimeRow{}, store.Project{}, err
	}
	projects, err := a.store.Projects(r.Context(), m.ID)
	if err != nil {
		return store.UptimeRow{}, store.Project{}, err
	}
	ids := make([]int64, 0, len(projects))
	for _, p := range projects {
		ids = append(ids, p.ID)
	}
	row, err := a.store.GetUptimeCheck(r.Context(), ids, id)
	if errors.Is(err, store.ErrNotFound) {
		return row, store.Project{}, errNotFound
	}
	if err != nil {
		return row, store.Project{}, err
	}
	for _, p := range projects {
		if p.ID == row.Check.ProjectID {
			return row, p, nil
		}
	}
	return row, store.Project{}, errNotFound
}

func (a *API) getUptimeCheck(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	row, p, err := a.orgUptimeCheck(r, m)
	if err != nil {
		return err
	}
	counts, err := a.uptimePeriodCounts(r, []int64{row.Check.ID})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, uptimeRowJSON{
		uptimeCheckJSON: uptimeCheckOut(row, p), Periods: counts[row.Check.ID], Recent: []uptimeResultJSON{},
	})
	return nil
}

type uptimeBucketJSON struct {
	Start    time.Time `json:"start"`
	Checks   int64     `json:"checks"`
	Failures int64     `json:"failures"`
	// AvgMS is null when every check in the bucket failed.
	AvgMS *int64 `json:"avg_ms"`
}

type downtimeJSON struct {
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at"`
	Reason    string     `json:"reason"`
}

type uptimeStatsJSON struct {
	Period string `json:"period"`
	// Bucket is the length of each bucket in seconds.
	Bucket    int                `json:"bucket"`
	Buckets   []uptimeBucketJSON `json:"buckets"`
	Downtimes []downtimeJSON     `json:"downtimes"`
}

func (a *API) getUptimeStats(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	row, _, err := a.orgUptimeCheck(r, m)
	if err != nil {
		return err
	}
	name := r.URL.Query().Get("period")
	if name == "" {
		name = "24h"
	}
	i := slices.IndexFunc(chartPeriods, func(p uptimePeriod) bool { return p.name == name })
	if i < 0 {
		return invalid(fieldErrors{"period": "Choose 6h, 24h, 7d or 30d."})
	}
	period := chartPeriods[i]
	since := a.now().Add(-period.length)
	// A bucket shorter than the check's interval would leave most bars empty.
	size := min(max(period.bucket, row.Check.Interval), period.length)
	buckets, err := a.store.UptimeSeries(r.Context(), row.Check.ID, since, size)
	if err != nil {
		return err
	}
	downtimes, err := a.store.UptimeDowntimes(r.Context(), row.Check.ID, since)
	if err != nil {
		return err
	}
	out := uptimeStatsJSON{
		Period: period.name, Bucket: int(size / time.Second),
		Buckets: make([]uptimeBucketJSON, 0, len(buckets)), Downtimes: make([]downtimeJSON, 0, len(downtimes)),
	}
	for _, b := range buckets {
		j := uptimeBucketJSON{Start: time.UnixMilli(b.Start).UTC(), Checks: b.Checks, Failures: b.Failures}
		if b.Checks > b.Failures {
			avg := b.AvgMS()
			j.AvgMS = &avg
		}
		out.Buckets = append(out.Buckets, j)
	}
	for _, d := range downtimes {
		out.Downtimes = append(out.Downtimes, downtimeJSON{
			StartedAt: time.UnixMilli(d.StartedAt).UTC(), EndedAt: millisOut(d.EndedAt), Reason: d.Reason,
		})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

type uptimeResultPageJSON struct {
	Results []uptimeResultJSON `json:"results"`
	Page    int                `json:"page"`
	Pages   int                `json:"pages"`
	Total   int64              `json:"total"`
}

func (a *API) listUptimeResults(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	row, _, err := a.orgUptimeCheck(r, m)
	if err != nil {
		return err
	}
	page, err := pageParam(r)
	if err != nil {
		return err
	}
	failed := r.URL.Query().Get("failed") == "true"
	total, err := a.store.CountUptimeResults(r.Context(), row.Check.ID, failed)
	if err != nil {
		return err
	}
	page, pages := pageOf(page, total, uptimeResultsPage)
	results, err := a.store.UptimeResults(r.Context(), row.Check.ID, failed, (page-1)*uptimeResultsPage, uptimeResultsPage)
	if err != nil {
		return err
	}
	out := uptimeResultPageJSON{Results: make([]uptimeResultJSON, 0, len(results)), Page: page, Pages: pages, Total: total}
	for _, res := range results {
		out.Results = append(out.Results, uptimeResultOut(res))
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (a *API) deleteUptimeCheck(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	row, _, err := a.orgUptimeCheck(r, m)
	if err != nil {
		return err
	}
	if err := a.store.DeleteUptimeCheck(r.Context(), row.Check.ID); errors.Is(err, store.ErrNotFound) {
		return errNotFound
	} else if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// UptimeChecker requests a check's URL once, for trying settings before saving them.
type UptimeChecker interface {
	Run(ctx context.Context, c uptime.Check) uptime.Result
}
