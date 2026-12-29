package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/auth"
	"github.com/tracelet-sh/tracelet/internal/store"
)

func TestTokensAPI(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	member := e.joinViaInvite(owner, "default", "member@acme.test", store.RoleMember)
	const path = "/api/v1/organizations/default/tokens"

	member.expect(http.StatusForbidden, "GET", path, nil)
	member.expect(http.StatusForbidden, "POST", path, map[string]string{"name": "CI"})
	if code := owner.do("POST", path, map[string]any{"name": " ", "expires_in_days": 0}).errorCode(t); code != "invalid" {
		t.Fatalf("bad token request = %s", code)
	}

	var created tokenJSON
	owner.expect(http.StatusCreated, "POST", path, map[string]any{"name": "Deploys", "expires_in_days": 30}).decode(t, &created)
	p, ok := auth.ParseOrgToken(created.Token)
	if !ok || p.Org != "default" || p.URL != "http://tracelet.test" {
		t.Fatalf("token %q has payload %+v", created.Token, p)
	}
	if want := "SENTRY_URL=http://tracelet.test\nSENTRY_ORG=default\nSENTRY_AUTH_TOKEN=" + created.Token + "\n"; created.Env != want {
		t.Fatalf("env = %q", created.Env)
	}
	if created.LastCharacters != created.Token[len(created.Token)-4:] || created.CreatedBy == nil ||
		created.ExpiresAt == nil || !created.ExpiresAt.Equal(e.clock().AddDate(0, 0, 30).Truncate(time.Millisecond)) {
		t.Fatalf("created = %+v", created)
	}

	var list []tokenJSON
	owner.expect(http.StatusOK, "GET", path, nil).decode(t, &list)
	if len(list) != 1 || list[0].Token != "" || list[0].Env != "" || list[0].Name != "Deploys" {
		t.Fatalf("list = %+v", list)
	}

	member.expect(http.StatusForbidden, "DELETE", path+"/"+itoa(created.ID), nil)
	owner.expect(http.StatusNoContent, "DELETE", path+"/"+itoa(created.ID), nil)
	owner.expect(http.StatusNotFound, "DELETE", path+"/"+itoa(created.ID), nil)
}

func TestRequireToken(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	mux := http.NewServeMux()
	mux.Handle("GET /api/0/organizations/{org}/check/", e.api.handle(e.api.requireToken(store.ScopeCI,
		func(w http.ResponseWriter, _ *http.Request, tok store.APIToken) error {
			writeJSON(w, http.StatusOK, map[string]string{"org": tok.OrgSlug})
			return nil
		})))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	check := func(org, header string) (int, string) {
		t.Helper()
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/api/0/organizations/"+org+"/check/", nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode, res.Header.Get("Content-Type")
	}

	var tok tokenJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/tokens",
		map[string]any{"name": "CI", "expires_in_days": 1}).decode(t, &tok)

	for _, c := range []struct {
		name, org, header string
		want              int
	}{
		{"no header", "default", "", http.StatusUnauthorized},
		{"not bearer", "default", "Basic " + tok.Token, http.StatusUnauthorized},
		{"unknown token", "default", "Bearer " + strings.Replace(tok.Token, tok.LastCharacters, "zzzz", 1), http.StatusUnauthorized},
		{"other org", "elsewhere", "Bearer " + tok.Token, http.StatusNotFound},
		{"valid", "default", "Bearer " + tok.Token, http.StatusOK},
		{"scheme is case-insensitive", "default", "bearer " + tok.Token, http.StatusOK},
	} {
		if got, _ := check(c.org, c.header); got != c.want {
			t.Errorf("%s: status %d, want %d", c.name, got, c.want)
		}
	}

	var list []tokenJSON
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/tokens", nil).decode(t, &list)
	if list[0].LastUsedAt == nil || !list[0].LastUsedAt.Equal(e.clock().Truncate(time.Millisecond)) {
		t.Fatalf("last used = %v", list[0].LastUsedAt)
	}

	owner.expect(http.StatusOK, "PATCH", "/api/v1/organizations/default", map[string]string{"slug": "renamed"})
	if got, _ := check("default", "Bearer "+tok.Token); got != http.StatusOK {
		t.Errorf("slug from the token after a rename: %d", got)
	}
	if got, _ := check("renamed", "Bearer "+tok.Token); got != http.StatusOK {
		t.Errorf("new slug after a rename: %d", got)
	}

	e.advance(25 * time.Hour)
	if got, _ := check("renamed", "Bearer "+tok.Token); got != http.StatusUnauthorized {
		t.Errorf("expired token: %d", got)
	}
}
