package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/traceletsh/tracelet/internal/config"
	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/store"
)

type access int

const (
	public access = iota
	signedIn
	member
	admin
	token
)

// A route missing here fails TestRouteAccess, so none is added without deciding who reaches it.
var routeAccess = map[string]access{
	"GET /api/v1/instance":                                 public,
	"POST /api/v1/setup":                                   public,
	"POST /api/v1/auth/login":                              public,
	"POST /api/v1/auth/logout":                             public,
	"POST /api/v1/auth/signup":                             public,
	"GET /api/v1/invites/{token}":                          public,
	"POST /api/v1/invites/{token}/accept":                  public,
	"GET /api/v1/me":                                       signedIn,
	"POST /api/v1/organizations":                           signedIn,
	"GET /api/v1/alerts/webhook-verification":              signedIn,
	"PATCH /api/v1/organizations/{org}":                    admin,
	"POST /api/v1/organizations/{org}/onboarding/complete": member,

	"GET /api/v1/organizations/{org}/members":             member,
	"PATCH /api/v1/organizations/{org}/members/{user}":    admin,
	"DELETE /api/v1/organizations/{org}/members/{user}":   admin,
	"GET /api/v1/organizations/{org}/invites":             admin,
	"POST /api/v1/organizations/{org}/invites":            admin,
	"DELETE /api/v1/organizations/{org}/invites/{invite}": admin,

	"GET /api/v1/organizations/{org}/projects":                                     member,
	"POST /api/v1/organizations/{org}/projects":                                    admin,
	"GET /api/v1/organizations/{org}/projects/{project}":                           member,
	"PATCH /api/v1/organizations/{org}/projects/{project}":                         admin,
	"DELETE /api/v1/organizations/{org}/projects/{project}":                        admin,
	"GET /api/v1/organizations/{org}/projects/{project}/keys":                      member,
	"POST /api/v1/organizations/{org}/projects/{project}/keys":                     admin,
	"PATCH /api/v1/organizations/{org}/projects/{project}/keys/{key}":              admin,
	"DELETE /api/v1/organizations/{org}/projects/{project}/keys/{key}":             admin,
	"GET /api/v1/organizations/{org}/projects/{project}/overview":                  member,
	"GET /api/v1/organizations/{org}/projects/{project}/releases":                  member,
	"GET /api/v1/organizations/{org}/projects/{project}/releases/{version}":        member,
	"GET /api/v1/organizations/{org}/projects/{project}/sourcemaps":                member,
	"GET /api/v1/organizations/{org}/projects/{project}/sourcemaps/setup":          member,
	"GET /api/v1/organizations/{org}/projects/{project}/otel/setup":                member,
	"GET /api/v1/organizations/{org}/projects/{project}/sourcemaps/{bundle}/files": member,
	"DELETE /api/v1/organizations/{org}/projects/{project}/sourcemaps/{bundle}":    admin,

	"GET /api/v1/organizations/{org}/environments":    member,
	"GET /api/v1/organizations/{org}/releases":        member,
	"GET /api/v1/organizations/{org}/releases/health": member,
	"GET /api/v1/organizations/{org}/traces":          member,
	"GET /api/v1/organizations/{org}/traces/{trace}":  member,
	"GET /api/v1/organizations/{org}/logs":            member,
	"GET /api/v1/organizations/{org}/logs/volume":     member,
	"GET /api/v1/organizations/{org}/logs/patterns":   member,
	"GET /api/v1/organizations/{org}/logs/setup":      member,

	"GET /api/v1/organizations/{org}/monitors":           member,
	"POST /api/v1/organizations/{org}/monitors":          admin,
	"GET /api/v1/organizations/{org}/monitors/{monitor}": member,
	// Members may mute a monitor; its settings need an admin.
	"PATCH /api/v1/organizations/{org}/monitors/{monitor}":     member,
	"DELETE /api/v1/organizations/{org}/monitors/{monitor}":    admin,
	"GET /api/v1/organizations/{org}/monitors/{monitor}/runs":  member,
	"GET /api/v1/organizations/{org}/monitors/{monitor}/setup": member,

	"GET /api/v1/organizations/{org}/issues":                        member,
	"PATCH /api/v1/organizations/{org}/issues":                      member,
	"GET /api/v1/organizations/{org}/issues/{issue}":                member,
	"PATCH /api/v1/organizations/{org}/issues/{issue}":              member,
	"GET /api/v1/organizations/{org}/issues/{issue}/events":         member,
	"GET /api/v1/organizations/{org}/issues/{issue}/tags":           member,
	"GET /api/v1/organizations/{org}/issues/{issue}/tags/{key}":     member,
	"GET /api/v1/organizations/{org}/issues/{issue}/events/{event}": member,

	"GET /api/v1/organizations/{org}/notifications":                         member,
	"PATCH /api/v1/organizations/{org}/notifications":                       member,
	"POST /api/v1/organizations/{org}/notifications/weekly-summary/preview": member,

	"GET /api/v1/organizations/{org}/tokens":            admin,
	"POST /api/v1/organizations/{org}/tokens":           admin,
	"DELETE /api/v1/organizations/{org}/tokens/{token}": admin,

	"GET /api/v1/organizations/{org}/alerts/channels":                 admin,
	"POST /api/v1/organizations/{org}/alerts/channels":                admin,
	"PATCH /api/v1/organizations/{org}/alerts/channels/{channel}":     admin,
	"DELETE /api/v1/organizations/{org}/alerts/channels/{channel}":    admin,
	"POST /api/v1/organizations/{org}/alerts/channels/{channel}/test": admin,
	"GET /api/v1/organizations/{org}/alerts/rules":                    admin,
	"POST /api/v1/organizations/{org}/alerts/rules":                   admin,
	"PATCH /api/v1/organizations/{org}/alerts/rules/{rule}":           admin,
	"DELETE /api/v1/organizations/{org}/alerts/rules/{rule}":          admin,

	"GET /api/0/organizations/{org}/{$}":                             token,
	"GET /api/0/organizations/{org}/chunk-upload/":                   token,
	"POST /api/0/organizations/{org}/chunk-upload/":                  token,
	"POST /api/0/organizations/{org}/artifactbundle/assemble/":       token,
	"POST /api/0/organizations/{org}/releases/{$}":                   token,
	"GET /api/0/organizations/{org}/releases/{version}/{$}":          token,
	"PUT /api/0/organizations/{org}/releases/{version}/{$}":          token,
	"POST /api/0/organizations/{org}/releases/{version}/deploys/{$}": token,
	"POST /api/0/projects/{org}/{project}/releases/{$}":              token,
	"GET /api/0/projects/{org}/{project}/releases/{version}/{$}":     token,
	"PUT /api/0/projects/{org}/{project}/releases/{version}/{$}":     token,
	"GET /api/0/organizations/{org}/repos/{$}":                       token,
}

// bodies are requests a route checks before the caller's role.
var bodies = map[string]any{
	"PATCH /api/v1/organizations/{org}/members/{user}": map[string]string{"role": "member"},
}

var catchAll = []string{"/api/", "/api/0/"}

type patterns []string

func (p *patterns) Handle(pattern string, _ http.Handler) { *p = append(*p, pattern) }

type accessSeed struct {
	e                      *env
	owner, adminC, memberC *client
	outsider               *client
	ids                    map[string]string
	token, betaToken       string
}

func newAccessSeed(t *testing.T) *accessSeed {
	t.Helper()
	e := newEnv(t, func(c *config.Auth) { c.AllowSignup = true })
	s := &accessSeed{e: e, owner: e.setUp()}
	s.adminC = e.joinViaInvite(s.owner, "default", "admin@acme.test", store.RoleAdmin)
	s.memberC = e.joinViaInvite(s.owner, "default", "member@acme.test", store.RoleMember)
	s.outsider = e.client()
	s.outsider.expect(http.StatusCreated, "POST", "/api/v1/auth/signup", account("Out", "out@beta.test"))
	var beta organizationJSON
	s.outsider.expect(http.StatusCreated, "POST", "/api/v1/organizations", organizationRequest{Name: "Beta"}).decode(t, &beta)
	s.outsider.expect(http.StatusCreated, "POST", "/api/v1/organizations/"+beta.Slug+"/projects", createProjectRequest{Name: "Other", Platform: "go"})

	org := "/api/v1/organizations/default"
	var shop projectJSON
	s.owner.expect(http.StatusCreated, "POST", org+"/projects", createProjectRequest{Name: "Shop", Platform: "python"}).decode(t, &shop)
	var keys []projectKeyJSON
	s.owner.expect(http.StatusOK, "GET", org+"/projects/shop/keys", nil).decode(t, &keys)
	now := e.clock()
	e.saveIssueEvent(shop.ID, "0123456789abcdef0123456789abcdef", "h1", "boom", "shop@1.0", now)
	e.saveTraceEvent(shop.ID, "1123456789abcdef0123456789abcdef", 1, now)
	var list struct {
		Issues []issueJSON `json:"issues"`
	}
	s.owner.expect(http.StatusOK, "GET", org+"/issues", nil).decode(t, &list)
	var issue issueJSON
	for _, i := range list.Issues {
		if i.Title == "ValueError: boom" {
			issue = i
		}
	}

	name := "Nightly"
	var mon monitorJSON
	s.owner.expect(http.StatusCreated, "POST", org+"/monitors", monitorInput{
		Project: "shop", Name: &name, Schedule: &scheduleInput{Type: monitor.Crontab, Crontab: "0 * * * *", Timezone: "UTC"},
	}).decode(t, &mon)
	var ch channelJSON
	s.owner.expect(http.StatusCreated, "POST", org+"/alerts/channels",
		map[string]string{"kind": "webhook", "name": "Hook", "url": "https://hook.example.com/in"}).decode(t, &ch)
	var rule ruleJSON
	s.owner.expect(http.StatusCreated, "POST", org+"/alerts/rules", map[string]any{"name": "New", "on_new_issue": true, "channel_ids": []int64{ch.ID}}).decode(t, &rule)
	var tok, betaTok tokenJSON
	s.owner.expect(http.StatusCreated, "POST", org+"/tokens", map[string]any{"name": "CI"}).decode(t, &tok)
	s.outsider.expect(http.StatusCreated, "POST", "/api/v1/organizations/"+beta.Slug+"/tokens", map[string]any{"name": "CI"}).decode(t, &betaTok)
	var inv inviteJSON
	s.owner.expect(http.StatusCreated, "POST", org+"/invites", inviteRequest{Email: "later@acme.test", Role: store.RoleMember}).decode(t, &inv)
	alpha, err := e.store.ProjectByID(t.Context(), shop.ID)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := e.store.CreateArtifactBundle(t.Context(), store.NewArtifactBundle{
		OrganizationID: alpha.OrganizationID, Checksum: strings.Repeat("a", 40), ProjectIDs: []int64{shop.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	var members []memberJSON
	s.owner.expect(http.StatusOK, "GET", org+"/members", nil).decode(t, &members)
	var adminID int64
	for _, m := range members {
		if m.Email == "admin@acme.test" {
			adminID = m.UserID
		}
	}
	if issue.ID == 0 || adminID == 0 {
		t.Fatalf("issues %+v, admin %d", list.Issues, adminID)
	}

	s.token, s.betaToken = tok.Token, betaTok.Token
	s.ids = map[string]string{
		"beta":    beta.Slug,
		"project": shop.Slug,
		"key":     fmt.Sprint(keys[0].ID),
		"version": "shop@1.0",
		"bundle":  fmt.Sprint(bundle.ID),
		"trace":   apiTrace,
		"monitor": fmt.Sprint(mon.ID),
		"issue":   fmt.Sprint(issue.ID),
		"event":   "0123456789abcdef0123456789abcdef",
		"channel": fmt.Sprint(ch.ID),
		"rule":    fmt.Sprint(rule.ID),
		"token":   fmt.Sprint(tok.ID),
		"invite":  fmt.Sprint(inv.ID),
		// The admin: a member removing themselves is leaving, which members may do.
		"user": fmt.Sprint(adminID),
	}
	return s
}

func (s *accessSeed) path(pattern, org string) (method, path string) {
	method, path, _ = strings.Cut(pattern, " ")
	path = strings.TrimSuffix(path, "{$}")
	if strings.Contains(path, "/tags/{key}") {
		path = strings.Replace(path, "{key}", "release", 1)
	}
	path = strings.Replace(path, "{org}", org, 1)
	for name, v := range s.ids {
		path = strings.Replace(path, "{"+name+"}", v, 1)
	}
	return method, path
}

func withToken(t string) []string { return []string{"Authorization", "Bearer " + t} }

// Writes are only checked for being refused; the feature tests make them.
func TestRouteAccess(t *testing.T) {
	var registered patterns
	(&API{}).routes(&registered)
	for _, p := range registered {
		if _, ok := routeAccess[p]; !ok && !slices.Contains(catchAll, p) {
			t.Errorf("route %q is missing from routeAccess", p)
		}
	}
	for p := range routeAccess {
		if !slices.Contains(registered, p) {
			t.Errorf("routeAccess lists %q, which is not registered", p)
		}
	}
	if t.Failed() {
		return
	}

	s := newAccessSeed(t)
	anonymous := s.e.client()
	slices.Sort(registered)
	for _, pattern := range registered {
		who, ok := routeAccess[pattern]
		if !ok || who == public {
			continue
		}
		method, path := s.path(pattern, "default")
		body, ok := bodies[pattern]
		if !ok {
			body = map[string]any{}
		}
		check := func(c *client, want int, headers ...string) {
			t.Helper()
			r := c.do(method, path, body, headers...)
			if r.status != want {
				t.Errorf("%s %s: %d %s, want %d", method, path, r.status, r.body, want)
			}
		}
		switch who {
		case token:
			check(anonymous, http.StatusUnauthorized)
			check(anonymous, http.StatusNotFound, withToken(s.betaToken)...)
			if method == http.MethodGet && !strings.HasSuffix(path, "/repos/") {
				if r := anonymous.do(method, path, nil, withToken(s.token)...); r.status != http.StatusOK {
					t.Errorf("%s %s with the token: %d %s", method, path, r.status, r.body)
				}
			}
			continue
		case signedIn:
			check(anonymous, http.StatusUnauthorized)
			continue
		}

		check(anonymous, http.StatusUnauthorized)
		check(s.outsider, http.StatusNotFound)
		if _, rest, _ := strings.Cut(pattern, "{org}"); strings.Contains(rest, "{") {
			_, own := s.path(pattern, s.ids["beta"])
			if r := s.outsider.do(method, own, body); r.status != http.StatusNotFound {
				t.Errorf("%s %s, with alpha's IDs: %d %s, want 404", method, own, r.status, r.body)
			}
		}
		if who == admin {
			check(s.memberC, http.StatusForbidden)
		}
		if method == http.MethodGet {
			lowest := s.memberC
			if who == admin {
				lowest = s.adminC
			}
			if r := lowest.do(method, path, nil); r.status != http.StatusOK {
				t.Errorf("%s %s as the lowest role allowed: %d %s", method, path, r.status, r.body)
			}
		}
	}
}
