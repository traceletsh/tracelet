package sentryapi

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

type patterns []string

func (p *patterns) Handle(pattern string, _ http.Handler) { *p = append(*p, pattern) }

func TestRoutesNeedToken(t *testing.T) {
	c := newCLI(t)
	c.token = ""
	var registered patterns
	(&API{}).routes(&registered)
	path := strings.NewReplacer("{org}", "default", "{project}", "web", "{version}", "1.0", "{$}", "")
	for _, p := range registered {
		method, route, ok := strings.Cut(p, " ")
		if !ok {
			continue
		}
		if status, _ := c.do(method, path.Replace(route), nil, ""); status != http.StatusUnauthorized {
			t.Errorf("%s without a token = %d", p, status)
		}
	}
}

func TestRequireToken(t *testing.T) {
	c := newCLI(t)
	day := c.clock().Add(24 * time.Hour)
	token := c.newToken(c.owner, &day)
	check := func(org, header string) int {
		t.Helper()
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, c.srv.URL+"/api/0/organizations/"+org+"/", nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}

	for _, tc := range []struct {
		name, org, header string
		want              int
	}{
		{"no header", "default", "", http.StatusUnauthorized},
		{"not bearer", "default", "Basic " + token, http.StatusUnauthorized},
		{"unknown token", "default", "Bearer " + token[:len(token)-4] + "zzzz", http.StatusUnauthorized},
		{"other org", "elsewhere", "Bearer " + token, http.StatusNotFound},
		{"valid", "default", "Bearer " + token, http.StatusOK},
		{"scheme is case-insensitive", "default", "bearer " + token, http.StatusOK},
	} {
		if got := check(tc.org, tc.header); got != tc.want {
			t.Errorf("%s: status %d, want %d", tc.name, got, tc.want)
		}
	}

	tokens, err := c.store.APITokens(t.Context(), c.org.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tok := range tokens {
		if tok.ExpiresAt != nil && (tok.LastUsedAt == nil || !tok.LastUsedAt.Equal(c.clock().Truncate(time.Millisecond))) {
			t.Fatalf("last used = %v", tok.LastUsedAt)
		}
	}

	renamed := c.org
	renamed.Slug = "renamed"
	if err := c.store.UpdateOrganization(t.Context(), renamed); err != nil {
		t.Fatal(err)
	}
	if got := check("default", "Bearer "+token); got != http.StatusOK {
		t.Errorf("slug from the token after a rename: %d", got)
	}
	if got := check("renamed", "Bearer "+token); got != http.StatusOK {
		t.Errorf("new slug after a rename: %d", got)
	}

	c.advance(25 * time.Hour)
	if got := check("renamed", "Bearer "+token); got != http.StatusUnauthorized {
		t.Errorf("expired token: %d", got)
	}
}
