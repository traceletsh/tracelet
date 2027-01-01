package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/dsn"
	"github.com/traceletsh/tracelet/internal/store"
)

// Projects follow the organization's roles: owners and admins manage projects and client keys,
// members can view them and copy DSNs.

// requireProject loads the {project} path value from the member's organization.
func (a *API) requireProject(h func(w http.ResponseWriter, r *http.Request, m store.Membership, p store.Project) error) handlerFunc {
	return a.requireMember(func(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
		p, err := a.store.ProjectBySlug(r.Context(), m.ID, r.PathValue("project"))
		if err != nil {
			return err
		}
		return h(w, r, m, p)
	})
}

type activityJSON struct {
	Errors int64 `json:"errors"`
	Traces int64 `json:"traces"`
	Logs   int64 `json:"logs"`
}

type projectListJSON struct {
	projectJSON
	// Activity24h is what the project sent in the last 24 hours, only when asked for with
	// activity=true.
	Activity24h *activityJSON `json:"activity_24h,omitempty"`
}

func (a *API) listProjects(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	projects, err := a.store.Projects(r.Context(), m.ID)
	if err != nil {
		return err
	}
	var activity map[int64]store.ProjectActivity
	if r.URL.Query().Get("activity") == "true" {
		ids := make([]int64, len(projects))
		for i, p := range projects {
			ids[i] = p.ID
		}
		if activity, err = a.store.ProjectsActivity(r.Context(), ids, a.now().Add(-24*time.Hour)); err != nil {
			return err
		}
	}
	out := make([]projectListJSON, 0, len(projects))
	for _, p := range projects {
		row := projectListJSON{projectJSON: toProject(p)}
		if activity != nil {
			act := activity[p.ID]
			row.Activity24h = &activityJSON{Errors: act.Errors, Traces: act.Traces, Logs: act.Logs}
		}
		out = append(out, row)
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

type createProjectRequest struct {
	Name     string `json:"name"`
	Platform string `json:"platform"`
}

func (a *API) createProject(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
	if !canManage(m.Role) {
		return errForbidden
	}
	var req createProjectRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	f := fieldErrors{}
	name := f.text("name", req.Name, maxShortNameLength)
	f.platform("platform", req.Platform)
	if err := f.err(); err != nil {
		return err
	}
	p, err := a.store.CreateProject(r.Context(), m.ID, name, req.Platform)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, toProject(p))
	return nil
}

func (a *API) getProject(w http.ResponseWriter, _ *http.Request, _ store.Membership, p store.Project) error {
	writeJSON(w, http.StatusOK, toProject(p))
	return nil
}

type updateProjectRequest struct {
	Name      *string `json:"name"`
	Slug      *string `json:"slug"`
	Platform  *string `json:"platform"`
	ScrubData *bool   `json:"scrub_data"`
}

func (a *API) updateProject(w http.ResponseWriter, r *http.Request, m store.Membership, p store.Project) error {
	if !canManage(m.Role) {
		return errForbidden
	}
	var req updateProjectRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	// As for organizations, only changed values are checked.
	f := fieldErrors{}
	if req.Name != nil && strings.TrimSpace(*req.Name) != p.Name {
		p.Name = f.text("name", *req.Name, maxShortNameLength)
	}
	if req.Slug != nil && strings.TrimSpace(*req.Slug) != p.Slug {
		p.Slug = f.slug("slug", *req.Slug)
	}
	if req.Platform != nil {
		f.platform("platform", *req.Platform)
		p.Platform = *req.Platform
	}
	if err := f.err(); err != nil {
		return err
	}
	err := a.store.UpdateProject(r.Context(), p.ID, p.Name, p.Slug, p.Platform)
	if errors.Is(err, store.ErrConflict) {
		return invalid(fieldErrors{"slug": "Another project in this organization already uses this URL."})
	}
	if err != nil {
		return err
	}
	if req.ScrubData != nil && *req.ScrubData != p.ScrubData {
		if err := a.store.SetProjectScrubbing(r.Context(), p.ID, *req.ScrubData); err != nil {
			return err
		}
		p.ScrubData = *req.ScrubData
		// Ingestion reads the setting with the client key, which it caches.
		a.keysChanged()
	}
	writeJSON(w, http.StatusOK, toProject(p))
	return nil
}

func (a *API) deleteProject(w http.ResponseWriter, r *http.Request, m store.Membership, p store.Project) error {
	if !canManage(m.Role) {
		return errForbidden
	}
	if err := a.store.DeleteProject(r.Context(), p.ID); err != nil {
		return err
	}
	a.keysChanged()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *API) toProjectKey(k store.ProjectKey) projectKeyJSON {
	return projectKeyJSON{
		ID:            k.ID,
		Label:         k.Label,
		PublicKey:     k.PublicKey,
		DSN:           dsn.Build(a.ingestURL, k.PublicKey, k.ProjectID),
		Active:        k.Active,
		RateLimit:     toRateLimit(k.RateLimit),
		SpanRateLimit: toRateLimit(k.SpanRateLimit),
		LogRateLimit:  toRateLimit(k.LogRateLimit),
		CreatedAt:     k.CreatedAt,
	}
}

func (a *API) listProjectKeys(w http.ResponseWriter, r *http.Request, _ store.Membership, p store.Project) error {
	keys, err := a.store.ProjectKeys(r.Context(), p.ID)
	if err != nil {
		return err
	}
	out := make([]projectKeyJSON, 0, len(keys))
	for _, k := range keys {
		out = append(out, a.toProjectKey(k))
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

type createProjectKeyRequest struct {
	Label string `json:"label"`
}

func (a *API) createProjectKey(w http.ResponseWriter, r *http.Request, m store.Membership, p store.Project) error {
	if !canManage(m.Role) {
		return errForbidden
	}
	var req createProjectKeyRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	f := fieldErrors{}
	label := f.text("label", req.Label, maxShortNameLength)
	if err := f.err(); err != nil {
		return err
	}
	k, err := a.store.CreateProjectKey(r.Context(), p.ID, label)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, a.toProjectKey(k))
	return nil
}

type updateProjectKeyRequest struct {
	Label         *string                 `json:"label"`
	Active        *bool                   `json:"is_active"`
	RateLimit     nullable[rateLimitJSON] `json:"rate_limit"`
	SpanRateLimit nullable[rateLimitJSON] `json:"span_rate_limit"`
	LogRateLimit  nullable[rateLimitJSON] `json:"log_rate_limit"`
}

func (a *API) updateProjectKey(w http.ResponseWriter, r *http.Request, m store.Membership, p store.Project) error {
	if !canManage(m.Role) {
		return errForbidden
	}
	k, err := a.projectKey(r, p)
	if err != nil {
		return err
	}
	var req updateProjectKeyRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	f := fieldErrors{}
	if req.Label != nil {
		k.Label = f.text("label", *req.Label, maxShortNameLength)
	}
	if req.Active != nil {
		k.Active = *req.Active
	}
	if req.RateLimit.Set {
		k.RateLimit = f.rateLimit("rate_limit", req.RateLimit.Value)
	}
	if req.SpanRateLimit.Set {
		k.SpanRateLimit = f.rateLimit("span_rate_limit", req.SpanRateLimit.Value)
	}
	if req.LogRateLimit.Set {
		k.LogRateLimit = f.rateLimit("log_rate_limit", req.LogRateLimit.Value)
	}
	if err := f.err(); err != nil {
		return err
	}
	if err := a.store.UpdateProjectKey(r.Context(), k); err != nil {
		return err
	}
	a.keysChanged()
	writeJSON(w, http.StatusOK, a.toProjectKey(k))
	return nil
}

func (a *API) deleteProjectKey(w http.ResponseWriter, r *http.Request, m store.Membership, p store.Project) error {
	if !canManage(m.Role) {
		return errForbidden
	}
	k, err := a.projectKey(r, p)
	if err != nil {
		return err
	}
	if err := a.store.DeleteProjectKey(r.Context(), p.ID, k.ID); err != nil {
		return err
	}
	a.keysChanged()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *API) projectKey(r *http.Request, p store.Project) (store.ProjectKey, error) {
	id, err := strconv.ParseInt(r.PathValue("key"), 10, 64)
	if err != nil {
		return store.ProjectKey{}, errNotFound
	}
	return a.store.ProjectKey(r.Context(), p.ID, id)
}
