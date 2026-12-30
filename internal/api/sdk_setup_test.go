package api

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestSDKSetup(t *testing.T) {
	c := newCLI(t)
	var guides []setupGuideJSON
	c.owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/web/sdk/setup", nil).decode(t, &guides)
	var keys []projectKeyJSON
	c.owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/web/keys", nil).decode(t, &keys)
	ids := make([]string, len(guides))
	for i, g := range guides {
		ids[i] = g.ID
		if !strings.HasPrefix(g.DocsURL, "https://docs.sentry.io/") {
			t.Errorf("%s links to %q", g.ID, g.DocsURL)
		}
		if !slices.ContainsFunc(g.Steps, func(s setupStepJSON) bool { return strings.Contains(s.Code, keys[0].DSN) }) {
			t.Errorf("%s does not use the DSN %s", g.ID, keys[0].DSN)
		}
	}
	if !slices.Equal(ids, []string{"javascript", "node", "python", "go", "other"}) {
		t.Fatalf("guides = %v", ids)
	}

	c.owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", map[string]string{"name": "API", "platform": "go"})
	c.owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/api/sdk/setup", nil).decode(t, &guides)
	if guides[0].ID != "go" || guides[1].ID != "javascript" {
		t.Fatalf("a Go project starts with %s, then %s", guides[0].ID, guides[1].ID)
	}
}
