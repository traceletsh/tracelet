package api

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tracelet-sh/tracelet/internal/store"
)

// Builds create, finalize and deploy releases with sentry-cli or the bundler plugins, in two
// forms: sentry-cli 2 addresses one project (/projects/{org}/{project}/releases/), newer
// tools the organization, naming projects in the body or meaning every project that has the
// release. Commits are not linked to releases yet.

func (a *API) sentryReleaseRoutes(mux *http.ServeMux) {
	org, project := "/api/0/organizations/{org}/releases/", "/api/0/projects/{org}/{project}/releases/"
	for _, base := range []string{org, project} {
		mux.Handle("POST "+base+"{$}", a.handleSentry(a.requireToken(store.ScopeCI, a.createSentryRelease)))
		mux.Handle("GET "+base+"{version}/{$}", a.handleSentry(a.requireToken(store.ScopeCI, a.getSentryRelease)))
		mux.Handle("PUT "+base+"{version}/{$}", a.handleSentry(a.requireToken(store.ScopeCI, a.updateSentryRelease)))
	}
	mux.Handle("POST "+org+"{version}/deploys/{$}", a.handleSentry(a.requireToken(store.ScopeCI, a.createSentryDeploy)))
	mux.Handle("GET /api/0/organizations/{org}/repos/{$}", a.handleSentry(a.requireToken(store.ScopeCI,
		func(http.ResponseWriter, *http.Request, store.APIToken) error { return errNoCommits })))
}

var errNoCommits = &Error{Status: http.StatusBadRequest, Code: "not_supported",
	Message: "Tracelet does not link commits to releases yet. Remove `sentry-cli releases set-commits` from your build for now."}

const maxVersionLength = 200

// versionPattern is Sentry's rule for release names, which sentry-cli applies too.
var versionPattern = regexp.MustCompile(`^[^/\r\n\t\f\v\\]+$`)

func checkVersion(v string) error {
	switch {
	case strings.TrimSpace(v) == "":
		return sentryBadRequest("Give the release a version.")
	case utf8.RuneCountInString(v) > maxVersionLength:
		return sentryBadRequest("A release version can be at most %d characters.", maxVersionLength)
	case !versionPattern.MatchString(v) || v == "." || v == ".." || v == "latest":
		return sentryBadRequest("%q is not a valid release version: it cannot contain slashes, backslashes or line breaks, or be ., .. or latest.", v)
	}
	return nil
}

type sentryProjectJSON struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type sentryReleaseJSON struct {
	Version      string              `json:"version"`
	ShortVersion string              `json:"shortVersion"`
	URL          *string             `json:"url"`
	DateCreated  time.Time           `json:"dateCreated"`
	DateReleased *time.Time          `json:"dateReleased"`
	LastEvent    *time.Time          `json:"lastEvent"`
	NewGroups    int                 `json:"newGroups"`
	Projects     []sentryProjectJSON `json:"projects"`
}

func toSentryRelease(r store.BuildRelease) sentryReleaseJSON {
	out := sentryReleaseJSON{Version: r.Version, ShortVersion: r.Version, DateCreated: r.CreatedAt, DateReleased: r.ReleasedAt}
	for _, p := range r.Projects {
		out.Projects = append(out.Projects, sentryProjectJSON{Slug: p.Slug, Name: p.Name})
	}
	return out
}

type sentryReleaseRequest struct {
	Version      string   `json:"version"`
	Projects     []string `json:"projects"`
	DateReleased string   `json:"dateReleased"`
}

// releaseProjects is the project in the path, or else the projects the body names; none
// means every project of the organization that has the release.
func (a *API) releaseProjects(r *http.Request, t store.APIToken, slugs []string) ([]int64, error) {
	if slug := r.PathValue("project"); slug != "" {
		slugs = []string{slug}
	}
	ids := make([]int64, 0, len(slugs))
	for _, slug := range slugs {
		p, err := a.store.ProjectBySlug(r.Context(), t.OrganizationID, slug)
		if errors.Is(err, store.ErrNotFound) {
			return nil, sentryBadRequest("There is no project %q in this organization.", slug)
		}
		if err != nil {
			return nil, err
		}
		ids = append(ids, p.ID)
	}
	return ids, nil
}

func parseSentryTime(field, v string) (*time.Time, error) {
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return nil, sentryBadRequest("%s must be an ISO 8601 time, like 2026-12-29T09:00:00Z.", field)
	}
	return &t, nil
}

func (a *API) createSentryRelease(w http.ResponseWriter, r *http.Request, t store.APIToken) error {
	var req sentryReleaseRequest
	if err := decodeLenient(w, r, &req); err != nil {
		return err
	}
	if err := checkVersion(req.Version); err != nil {
		return err
	}
	released, err := parseSentryTime("dateReleased", req.DateReleased)
	if err != nil {
		return err
	}
	ids, err := a.releaseProjects(r, t, req.Projects)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return sentryBadRequest("Name the projects the release is for.")
	}
	if err := a.store.CreateRelease(r.Context(), ids, req.Version); err != nil {
		return err
	}
	if released != nil {
		if err := a.store.FinalizeRelease(r.Context(), t.OrganizationID, ids, req.Version, *released); err != nil {
			return err
		}
	}
	return a.writeSentryRelease(w, r, t, ids, req.Version, http.StatusCreated)
}

func (a *API) getSentryRelease(w http.ResponseWriter, r *http.Request, t store.APIToken) error {
	ids, err := a.releaseProjects(r, t, nil)
	if err != nil {
		return err
	}
	return a.writeSentryRelease(w, r, t, ids, r.PathValue("version"), http.StatusOK)
}

// updateSentryRelease finalizes a release. Other changes builds send, such as commits, are
// accepted and left out.
func (a *API) updateSentryRelease(w http.ResponseWriter, r *http.Request, t store.APIToken) error {
	var req sentryReleaseRequest
	if err := decodeLenient(w, r, &req); err != nil {
		return err
	}
	released, err := parseSentryTime("dateReleased", req.DateReleased)
	if err != nil {
		return err
	}
	ids, err := a.releaseProjects(r, t, req.Projects)
	if err != nil {
		return err
	}
	version := r.PathValue("version")
	if released != nil {
		if err := a.store.FinalizeRelease(r.Context(), t.OrganizationID, ids, version, *released); err != nil {
			return err
		}
	}
	return a.writeSentryRelease(w, r, t, ids, version, http.StatusOK)
}

func (a *API) writeSentryRelease(w http.ResponseWriter, r *http.Request, t store.APIToken, ids []int64, version string, status int) error {
	rel, err := a.store.BuildRelease(r.Context(), t.OrganizationID, ids, version)
	if err != nil {
		return err
	}
	writeJSON(w, status, toSentryRelease(rel))
	return nil
}

type sentryDeployRequest struct {
	Environment  string   `json:"environment"`
	Name         *string  `json:"name"`
	URL          *string  `json:"url"`
	DateStarted  *string  `json:"dateStarted"`
	DateFinished *string  `json:"dateFinished"`
	Projects     []string `json:"projects"`
}

type sentryDeployJSON struct {
	ID           string     `json:"id"`
	Environment  string     `json:"environment"`
	Name         *string    `json:"name"`
	URL          *string    `json:"url"`
	DateStarted  *time.Time `json:"dateStarted"`
	DateFinished time.Time  `json:"dateFinished"`
}

const maxEnvironmentLength = 64

func (a *API) createSentryDeploy(w http.ResponseWriter, r *http.Request, t store.APIToken) error {
	var req sentryDeployRequest
	if err := decodeLenient(w, r, &req); err != nil {
		return err
	}
	env := strings.TrimSpace(req.Environment)
	if env == "" || utf8.RuneCountInString(env) > maxEnvironmentLength || strings.ContainsAny(env, "/\r\n\t") {
		return sentryBadRequest("Give the deploy an environment of at most %d characters, without slashes or line breaks.", maxEnvironmentLength)
	}
	started, err := parseSentryTime("dateStarted", deref(req.DateStarted))
	if err != nil {
		return err
	}
	finished, err := parseSentryTime("dateFinished", deref(req.DateFinished))
	if err != nil {
		return err
	}
	if finished == nil {
		now := a.now()
		finished = &now
	}
	ids, err := a.releaseProjects(r, t, req.Projects)
	if err != nil {
		return err
	}
	d, err := a.store.CreateDeploy(r.Context(), t.OrganizationID, ids, r.PathValue("version"), store.Deploy{
		Environment: env, Name: deref(req.Name), URL: deref(req.URL), StartedAt: started, FinishedAt: *finished,
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, sentryDeployJSON{
		ID: strconv.FormatInt(d.ID, 10), Environment: d.Environment, Name: req.Name, URL: req.URL,
		DateStarted: d.StartedAt, DateFinished: d.FinishedAt,
	})
	return nil
}
