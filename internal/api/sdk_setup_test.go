package api

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestSDKSetup(t *testing.T) {
	c := newCLI(t)
	guidesOf := func(platform string) []string {
		t.Helper()
		slug := "p-" + platform
		c.owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", map[string]string{"name": slug, "platform": platform})
		var guides []setupGuideJSON
		c.owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/"+slug+"/sdk/setup", nil).decode(t, &guides)
		var keys []projectKeyJSON
		c.owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/"+slug+"/keys", nil).decode(t, &keys)
		ids := make([]string, len(guides))
		for i, g := range guides {
			ids[i] = g.ID
			if !strings.HasPrefix(g.DocsURL, "https://docs.sentry.io/") {
				t.Errorf("%s links to %q", g.ID, g.DocsURL)
			}
			if !slices.ContainsFunc(g.Steps, func(s setupStepJSON) bool { return strings.Contains(s.Code, keys[0].DSN) }) {
				t.Errorf("%s does not use the DSN %s", g.ID, keys[0].DSN)
			}
			if !slices.ContainsFunc(g.Steps, func(s setupStepJSON) bool {
				return strings.Contains(s.Code, "races_sample_rate") || strings.Contains(s.Code, "racesSampleRate") ||
					strings.Contains(s.Code, "TracesSampleRate") || strings.Contains(s.Description, "traces sample rate")
			}) {
				t.Errorf("%s does not turn on tracing", g.ID)
			}
		}
		return ids
	}
	// A project is made for one language, so it gets that guide alone; Other offers them all.
	for platform, want := range map[string][]string{
		"javascript": {"javascript"},
		"go":         {"go"},
		"java":       {"other"},
		"other":      {"other", "javascript", "node", "python", "go"},
	} {
		if got := guidesOf(platform); !slices.Equal(got, want) {
			t.Errorf("%s: guides = %v", platform, got)
		}
	}
}
