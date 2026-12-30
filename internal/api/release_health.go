package api

import (
	"net/http"
	"time"

	"github.com/traceletsh/tracelet/internal/health"
	"github.com/traceletsh/tracelet/internal/store"
)

const releasesWithHealth = 100

var healthPeriods = map[string]time.Duration{
	"24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "14d": 14 * 24 * time.Hour, "30d": 30 * 24 * time.Hour,
}

const defaultHealthPeriod = "7d"

type healthCountsJSON struct {
	Total    int64 `json:"total"`
	Errored  int64 `json:"errored"`
	Abnormal int64 `json:"abnormal"`
	// Failed counts those that crashed or hit an unhandled error.
	Failed int64 `json:"failed"`
	// CrashFree is the share without a failure, from 0 to 1; null when there are none.
	CrashFree *float64 `json:"crash_free"`
}

type healthUsersJSON struct {
	Total     int64    `json:"total"`
	Failed    int64    `json:"failed"`
	CrashFree *float64 `json:"crash_free"`
}

type releaseHealthJSON struct {
	Project     issueProjectJSON `json:"project"`
	Version     string           `json:"version"`
	FirstSeenAt time.Time        `json:"first_seen_at"`
	LastSeenAt  time.Time        `json:"last_seen_at"`
	Sessions    healthCountsJSON `json:"sessions"`
	Requests    healthCountsJSON `json:"requests"`
	Users       healthUsersJSON  `json:"users"`
	// Adoption is the release's share of its project's sessions in the period, or of its
	// requests when the project reports no sessions; null when it reports neither.
	Adoption  *float64 `json:"adoption"`
	NewIssues int64    `json:"new_issues"`
}

func share(part, total int64) *float64 {
	if total == 0 {
		return nil
	}
	v := float64(part) / float64(total)
	return &v
}

func countsOut(c store.HealthCounts) healthCountsJSON {
	return healthCountsJSON{
		Total: c.Total(), Errored: c[health.Errored], Abnormal: c[health.Abnormal], Failed: c.Failed(),
		CrashFree: share(c.Total()-c.Failed(), c.Total()),
	}
}

func releaseHealthOut(r store.ReleaseHealth, p store.Project, adoption *float64) releaseHealthJSON {
	return releaseHealthJSON{
		Project: issueProjectJSON{ID: p.ID, Slug: p.Slug, Name: p.Name, Platform: p.Platform},
		Version: r.Version, FirstSeenAt: r.FirstSeenAt, LastSeenAt: r.LastSeenAt,
		Sessions: countsOut(r.Sessions), Requests: countsOut(r.Requests),
		Users:     healthUsersJSON{Total: r.Users, Failed: r.FailedUsers, CrashFree: share(r.Users-r.FailedUsers, r.Users)},
		Adoption:  adoption,
		NewIssues: r.NewIssues,
	}
}

// healthWindow reads the period parameter as the hours it covers, ending with the current one.
func (a *API) healthWindow(r *http.Request, f fieldErrors) (since, until time.Time) {
	period := r.URL.Query().Get("period")
	if period == "" {
		period = defaultHealthPeriod
	}
	d, ok := healthPeriods[period]
	if !ok {
		f["period"] = "Choose 24h, 7d, 14d or 30d."
	}
	until = a.now().UTC().Truncate(time.Hour).Add(time.Hour)
	return until.Add(-d), until
}

// adoptions gives each release its share of its project's sessions, or requests.
func adoptions(list []store.ReleaseHealth) []*float64 {
	type totals struct{ sessions, requests int64 }
	byProject := map[int64]*totals{}
	for _, r := range list {
		if byProject[r.ProjectID] == nil {
			byProject[r.ProjectID] = &totals{}
		}
		byProject[r.ProjectID].sessions += r.Sessions.Total()
		byProject[r.ProjectID].requests += r.Requests.Total()
	}
	out := make([]*float64, len(list))
	for i, r := range list {
		t := byProject[r.ProjectID]
		if t.sessions > 0 {
			out[i] = share(r.Sessions.Total(), t.sessions)
		} else {
			out[i] = share(r.Requests.Total(), t.requests)
		}
	}
	return out
}

func (a *API) listReleaseHealth(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	params := r.URL.Query()
	f := fieldErrors{}
	projects, ids, err := a.projectsNamed(r, m, params["project"], f)
	if err != nil {
		return err
	}
	envs := scopeValues(params["environment"], "environment", f)
	since, until := a.healthWindow(r, f)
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
	list, err := a.store.ReleaseHealthList(r.Context(), store.ReleaseFilter{
		ProjectIDs: ids, Environments: envs, Since: since, Until: until, Limit: releasesWithHealth,
	})
	if err != nil {
		return err
	}
	adoption := adoptions(list)
	out := make([]releaseHealthJSON, 0, len(list))
	for i, rel := range list {
		out = append(out, releaseHealthOut(rel, byID[rel.ProjectID], adoption[i]))
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

type healthPointJSON struct {
	Hour     time.Time        `json:"hour"`
	Sessions healthCountsJSON `json:"sessions"`
	Requests healthCountsJSON `json:"requests"`
}

type deployJSON struct {
	Environment string     `json:"environment"`
	Name        *string    `json:"name"`
	URL         *string    `json:"url"`
	StartedAt   *time.Time `json:"started_at"`
	FinishedAt  time.Time  `json:"finished_at"`
}

type releaseDetailJSON struct {
	releaseHealthJSON
	// Previous is the latest earlier release with sessions or requests in the period.
	Previous *releaseHealthJSON `json:"previous"`
	// Series has the hours of the period with any sessions or requests, oldest first.
	Series  []healthPointJSON `json:"series"`
	Deploys []deployJSON      `json:"deploys"`
}

func (a *API) getReleaseHealth(w http.ResponseWriter, r *http.Request, _ store.Membership, p store.Project) error {
	version := r.PathValue("version")
	params := r.URL.Query()
	f := fieldErrors{}
	envs := scopeValues(params["environment"], "environment", f)
	since, until := a.healthWindow(r, f)
	if err := f.err(); err != nil {
		return err
	}
	filter := store.ReleaseFilter{ProjectIDs: []int64{p.ID}, Environments: envs, Since: since, Until: until, Version: version, Limit: 1}
	list, err := a.store.ReleaseHealthList(r.Context(), filter)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return errNotFound
	}
	out := releaseDetailJSON{releaseHealthJSON: releaseHealthOut(list[0], p, nil), Series: []healthPointJSON{}, Deploys: []deployJSON{}}

	// The release to compare with is the latest before this one that had sessions or requests
	// in the period, skipping releases nothing ran.
	earlier, err := a.store.ReleaseHealthList(r.Context(), store.ReleaseFilter{
		ProjectIDs: []int64{p.ID}, Environments: envs, Since: since, Until: until, Limit: releasesWithHealth,
	})
	if err != nil {
		return err
	}
	for _, e := range earlier {
		before := e.FirstSeenAt.Before(list[0].FirstSeenAt) || (e.FirstSeenAt.Equal(list[0].FirstSeenAt) && e.Version < version)
		if before && e.Version != version && e.Sessions.Total()+e.Requests.Total() > 0 {
			j := releaseHealthOut(e, p, nil)
			out.Previous = &j
			break
		}
	}

	series, err := a.store.ReleaseHealthSeries(r.Context(), filter)
	if err != nil {
		return err
	}
	for _, pt := range series {
		out.Series = append(out.Series, healthPointJSON{Hour: pt.Hour, Sessions: countsOut(pt.Sessions), Requests: countsOut(pt.Requests)})
	}
	deploys, err := a.store.ReleaseDeploys(r.Context(), p.ID, version)
	if err != nil {
		return err
	}
	for _, d := range deploys {
		out.Deploys = append(out.Deploys, deployJSON{
			Environment: d.Environment, Name: optional(d.Name), URL: optional(d.URL), StartedAt: d.StartedAt, FinishedAt: d.FinishedAt,
		})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}
