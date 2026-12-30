package api

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/store"
)

const (
	bundlesPerPage = 50
	filesShown     = 500
)

type bundleJSON struct {
	ID int64 `json:"id"`
	// BundleID is the ID sentry-cli 2 gave the upload; empty from other uploaders.
	BundleID   string     `json:"bundle_id"`
	Release    string     `json:"release"`
	Dist       string     `json:"dist"`
	FileCount  int64      `json:"file_count"`
	Size       int64      `json:"size"`
	DebugIDs   int64      `json:"debug_ids"`
	Projects   int64      `json:"projects"`
	TokenName  *string    `json:"token_name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

type bundlePageJSON struct {
	Bundles []bundleJSON `json:"bundles"`
	// Count and Size are for all the project's bundles, not only this page.
	Count      int64   `json:"count"`
	Size       int64   `json:"size"`
	NextCursor *string `json:"next_cursor"`
	// RetentionDays is how long bundles are kept after they last resolved an event.
	RetentionDays int `json:"retention_days"`
}

func (a *API) listBundles(w http.ResponseWriter, r *http.Request, _ store.Membership, p store.Project) error {
	var before int64
	if c := r.URL.Query().Get("cursor"); c != "" {
		n, err := strconv.ParseInt(c, 10, 64)
		if err != nil || n <= 0 {
			return invalid(fieldErrors{"cursor": "This page no longer exists; start from the first page."})
		}
		before = n
	}
	bundles, err := a.store.ProjectBundles(r.Context(), p.ID, before, bundlesPerPage+1)
	if err != nil {
		return err
	}
	stats, err := a.store.ProjectBundleStats(r.Context(), p.ID)
	if err != nil {
		return err
	}
	out := bundlePageJSON{
		Bundles: make([]bundleJSON, 0, len(bundles)), Count: stats.Bundles, Size: stats.Size,
		RetentionDays: int(a.sourceMapRetention / (24 * time.Hour)),
	}
	if len(bundles) > bundlesPerPage {
		bundles = bundles[:bundlesPerPage]
		next := strconv.FormatInt(bundles[len(bundles)-1].ID, 10)
		out.NextCursor = &next
	}
	for _, b := range bundles {
		out.Bundles = append(out.Bundles, bundleJSON{
			ID: b.ID, BundleID: b.BundleID, Release: b.Release, Dist: b.Dist, FileCount: b.FileCount, Size: b.Size,
			DebugIDs: b.DebugIDs, Projects: b.Projects, TokenName: optional(b.TokenName), CreatedAt: b.CreatedAt,
			LastUsedAt: b.LastUsedAt,
		})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

type bundleFileJSON struct {
	Path    string  `json:"path"`
	URL     string  `json:"url"`
	Type    string  `json:"type"`
	DebugID *string `json:"debug_id"`
	Size    int64   `json:"size"`
}

type bundleFilesJSON struct {
	Files []bundleFileJSON `json:"files"`
	// Total counts all the bundle's files; at most filesShown are listed.
	Total int64 `json:"total"`
}

func (a *API) listBundleFiles(w http.ResponseWriter, r *http.Request, _ store.Membership, p store.Project) error {
	id, err := pathID(r, "bundle")
	if err != nil {
		return err
	}
	files, total, err := a.store.ProjectBundleFiles(r.Context(), p.ID, id, filesShown)
	if err != nil {
		return err
	}
	out := bundleFilesJSON{Files: make([]bundleFileJSON, 0, len(files)), Total: total}
	for _, f := range files {
		out.Files = append(out.Files, bundleFileJSON{Path: f.Path, URL: f.URL, Type: f.Type, DebugID: optional(f.DebugID), Size: f.Size})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (a *API) deleteBundle(w http.ResponseWriter, r *http.Request, m store.Membership, p store.Project) error {
	if !canManage(m.Role) {
		return errForbidden
	}
	id, err := pathID(r, "bundle")
	if err != nil {
		return err
	}
	if err := a.store.RemoveProjectBundle(r.Context(), p.ID, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type setupStepJSON struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Language    string `json:"language"`
	Code        string `json:"code"`
}

type setupGuideJSON struct {
	ID      string          `json:"id"`
	Label   string          `json:"label"`
	Steps   []setupStepJSON `json:"steps"`
	DocsURL string          `json:"docs_url,omitempty"`
}

// sourceMapSetup returns how to upload a project's source maps, with this server's address
// and the organization and project filled in, the likeliest for its platform first.
func (a *API) sourceMapSetup(w http.ResponseWriter, _ *http.Request, m store.Membership, p store.Project) error {
	guides := sourceMapGuides(strings.TrimSuffix(a.publicURL.String(), "/"), m.Slug, p.Slug)
	// Servers are rarely built with Vite.
	if p.Platform == event.PlatformNode {
		slices.Reverse(guides)
	}
	writeJSON(w, http.StatusOK, guides)
	return nil
}

func sourceMapGuides(url, org, project string) []setupGuideJSON {
	return []setupGuideJSON{
		{
			ID:    "vite",
			Label: "Sentry Vite plugin",
			Steps: []setupStepJSON{
				{Title: "Install Sentry's Vite plugin", Language: "shell", Code: "npm install --save-dev @sentry/vite-plugin"},
				{
					Title:       "Add it to your Vite config",
					Description: "It uploads the source maps of every production build, and tags the built files so events find them.",
					Language:    "javascript",
					Code: `import { sentryVitePlugin } from '@sentry/vite-plugin'
import { defineConfig } from 'vite'

export default defineConfig({
  build: { sourcemap: true },
  plugins: [
    sentryVitePlugin({
      url: '` + url + `',
      org: '` + org + `',
      project: '` + project + `',
      authToken: process.env.SENTRY_AUTH_TOKEN,
    }),
  ],
})
`,
				},
				{
					Title:       "Build with a token",
					Description: "Use an organization token; in CI, keep it in a secret.",
					Language:    "shell",
					Code:        "SENTRY_AUTH_TOKEN=<your token> npm run build",
				},
			},
		},
		{
			ID:    "sentry-cli",
			Label: "sentry-cli",
			Steps: []setupStepJSON{
				{
					Title:       "Point sentry-cli at Tracelet",
					Description: "Use an organization token; in CI, keep it in a secret.",
					Language:    "shell",
					Code:        "export SENTRY_URL=" + url + "\nexport SENTRY_ORG=" + org + "\nexport SENTRY_AUTH_TOKEN=<your token>",
				},
				{
					Title:       "Tag the built files",
					Description: "Run it after the build, then deploy the files it changed, so events can name the source map they need.",
					Language:    "shell",
					Code:        "npx @sentry/cli sourcemaps inject ./dist",
				},
				{
					Title:    "Upload the source maps",
					Language: "shell",
					Code:     "npx @sentry/cli sourcemaps upload --project " + project + " ./dist",
				},
			},
		},
	}
}
