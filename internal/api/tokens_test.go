package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/auth"
	"github.com/traceletsh/tracelet/internal/store"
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
