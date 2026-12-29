package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func (c *cli) json(method, path string, body any) (int, map[string]any) {
	c.t.Helper()
	b, _ := json.Marshal(body)
	return c.do(method, path, b, "application/json")
}

func projectSlugs(release map[string]any) []string {
	var out []string
	ps, _ := release["projects"].([]any)
	for _, p := range ps {
		out = append(out, p.(map[string]any)["slug"].(string))
	}
	return out
}

// TestSentryCLI2Release makes the requests sentry-cli 2 makes for releases new, finalize,
// deploys new and info, which address the project.
func TestSentryCLI2Release(t *testing.T) {
	c := newCLI(t)
	base := "/api/0/projects/default/web/releases/"

	status, rel := c.json(http.MethodPost, base, map[string]any{"version": "1.0.0", "projects": []string{"web"}, "dateStarted": "2026-12-29T09:00:00Z"})
	if status != http.StatusCreated || rel["version"] != "1.0.0" || rel["dateReleased"] != nil || rel["newGroups"] != 0.0 {
		t.Fatalf("new = %d %v", status, rel)
	}
	status, rel = c.json(http.MethodPut, base+"1.0.0/", map[string]any{"projects": []string{"web"}, "dateReleased": "2026-12-29T09:05:00.123Z"})
	if status != http.StatusOK || rel["dateReleased"] != "2026-12-29T09:05:00.123Z" {
		t.Fatalf("finalize = %d %v", status, rel)
	}
	status, dep := c.json(http.MethodPost, "/api/0/organizations/default/releases/1.0.0/deploys/", map[string]any{
		"environment": "production", "name": "blue", "url": "https://example.com", "dateStarted": "2026-12-29T09:06:00Z", "dateFinished": "2026-12-29T09:07:00Z",
	})
	if status != http.StatusCreated || dep["environment"] != "production" || dep["name"] != "blue" || dep["dateFinished"] != "2026-12-29T09:07:00Z" {
		t.Fatalf("deploy = %d %v", status, dep)
	}
	if _, ok := dep["id"].(string); !ok {
		t.Errorf("deploy id = %v, want a string", dep["id"])
	}
	status, rel = c.do(http.MethodGet, base+"1.0.0/", nil, "")
	if status != http.StatusOK || rel["dateReleased"] == nil || len(projectSlugs(rel)) != 1 {
		t.Fatalf("info = %d %v", status, rel)
	}
	if status, _ := c.do(http.MethodGet, base+"2.0.0/", nil, ""); status != http.StatusNotFound {
		t.Errorf("info of an unknown release = %d", status)
	}
}

// TestSentryCLI4Release makes the requests sentry-cli 4 and the bundler plugins make, which
// address the organization and encode the version.
func TestSentryCLI4Release(t *testing.T) {
	c := newCLI(t)
	c.owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", map[string]string{"name": "API", "platform": "go"})
	base := "/api/0/organizations/default/releases/"

	status, rel := c.json(http.MethodPost, base, map[string]any{"version": "web@1.0.0+build.7", "projects": []string{"web", "api"}})
	if status != http.StatusCreated || len(projectSlugs(rel)) != 2 {
		t.Fatalf("new = %d %v", status, rel)
	}
	status, rel = c.json(http.MethodPut, base+"web%401.0.0%2Bbuild.7/", map[string]any{"dateReleased": "2026-12-29T09:05:00Z"})
	if status != http.StatusOK || rel["version"] != "web@1.0.0+build.7" || rel["dateReleased"] == nil {
		t.Fatalf("finalize = %d %v", status, rel)
	}
	status, dep := c.json(http.MethodPost, base+"web%401.0.0%2Bbuild.7/deploys/", map[string]any{"environment": "staging"})
	if status != http.StatusCreated || dep["dateFinished"] == nil || dep["name"] != nil {
		t.Fatalf("deploy = %d %v", status, dep)
	}
	if status, _ := c.json(http.MethodPost, base, map[string]any{"version": "web@1.0.0+build.7", "projects": []string{"web"}}); status != http.StatusCreated {
		t.Errorf("creating the release again = %d", status)
	}
}

func TestSentryReleaseErrors(t *testing.T) {
	c := newCLI(t)
	base := "/api/0/organizations/default/releases/"
	for name, body := range map[string]map[string]any{
		"no version":      {"projects": []string{"web"}},
		"slash":           {"version": "a/b", "projects": []string{"web"}},
		"dots":            {"version": "..", "projects": []string{"web"}},
		"line break":      {"version": "a\nb", "projects": []string{"web"}},
		"no projects":     {"version": "1.0"},
		"unknown project": {"version": "1.0", "projects": []string{"nope"}},
		"bad time":        {"version": "1.0", "projects": []string{"web"}, "dateReleased": "yesterday"},
	} {
		if status, out := c.json(http.MethodPost, base, body); status != http.StatusBadRequest || out["detail"] == nil {
			t.Errorf("%s: %d %v", name, status, out)
		}
	}
	if status, _ := c.json(http.MethodPut, base+"1.0/", map[string]any{"dateReleased": "2026-12-29T09:05:00Z"}); status != http.StatusNotFound {
		t.Errorf("finalizing an unknown release = %d", status)
	}
	if status, _ := c.json(http.MethodPost, base+"1.0/deploys/", map[string]any{"environment": "production"}); status != http.StatusNotFound {
		t.Errorf("deploying an unknown release = %d", status)
	}
	c.json(http.MethodPost, base, map[string]any{"version": "1.0", "projects": []string{"web"}})
	if status, _ := c.json(http.MethodPost, base+"1.0/deploys/", map[string]any{}); status != http.StatusBadRequest {
		t.Errorf("deploy without an environment = %d", status)
	}
	if status, out := c.do(http.MethodGet, "/api/0/organizations/default/repos/?cursor=", nil, ""); status != http.StatusBadRequest || out["detail"] == nil {
		t.Errorf("repos = %d %v", status, out)
	}
	c.token = ""
	if status, _ := c.json(http.MethodPost, base, map[string]any{"version": "2.0", "projects": []string{"web"}}); status != http.StatusUnauthorized {
		t.Errorf("without a token = %d", status)
	}
}
