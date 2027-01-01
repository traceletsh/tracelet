package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/artifact"
	"github.com/traceletsh/tracelet/internal/auth"
	"github.com/traceletsh/tracelet/internal/blob"
	"github.com/traceletsh/tracelet/internal/config"
	"github.com/traceletsh/tracelet/internal/db/dbtest"
	"github.com/traceletsh/tracelet/internal/store"
)

type env struct {
	t     *testing.T
	api   *API
	srv   *httptest.Server
	store *store.Store
	// artifacts stores source map uploads, which come in through the Sentry API.
	artifacts *artifact.Service

	mu  sync.Mutex
	now time.Time
	// keyChanges counts KeysChanged calls.
	keyChanges *atomic.Int64
}

func testAuthConfig() config.Auth {
	return config.Auth{
		LoginSessionTTL:   time.Hour,
		PasswordMinLength: 8,
		LoginMaxAttempts:  5,
		LoginWindow:       time.Minute,
		InviteTTL:         24 * time.Hour,
	}
}

func newEnv(t *testing.T, modify ...func(*config.Auth)) *env {
	t.Helper()
	cfg := testAuthConfig()
	for _, m := range modify {
		m(&cfg)
	}
	d := dbtest.Open(t)
	st := store.New(d)
	keyChanges := &atomic.Int64{}
	a, err := New(Options{
		Store:         st,
		Auth:          cfg,
		PublicURL:     &url.URL{Scheme: "http", Host: "tracelet.test"},
		IngestURL:     &url.URL{Scheme: "https", Host: "ingest.tracelet.test"},
		IngestGRPCURL: &url.URL{Scheme: "https", Host: "ingest.tracelet.test:4317"},
		Logger:        slog.New(slog.DiscardHandler),
		Passwords:     auth.PasswordParams{Memory: 64, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32},
		KeysChanged:   func() { keyChanges.Add(1) },
	})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, api: a, store: st, now: time.Now(), keyChanges: keyChanges, artifacts: &artifact.Service{
		Store: st, Blobs: blob.NewDatabase(d), Logger: slog.New(slog.DiscardHandler), MaxBundleSize: 1 << 20,
	}}
	a.now = e.clock
	st.SetClock(e.clock)
	e.srv = httptest.NewServer(a)
	t.Cleanup(e.srv.Close)
	return e
}

func (e *env) clock() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.now
}

func (e *env) advance(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.now = e.now.Add(d)
}

type client struct {
	e    *env
	http *http.Client
}

func (e *env) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e: e, http: &http.Client{Jar: jar}}
}

type response struct {
	status int
	header http.Header
	body   []byte
}

func (r response) decode(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
}

func (r response) errorCode(t *testing.T) string {
	t.Helper()
	var body struct {
		Error Error `json:"error"`
	}
	r.decode(t, &body)
	return body.Error.Code
}

func (c *client) do(method, path string, body any, headers ...string) response {
	c.e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.e.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(c.e.t.Context(), method, c.e.srv.URL+path, rd)
	if err != nil {
		c.e.t.Fatal(err)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return response{status: res.StatusCode, header: res.Header, body: b}
}

func (c *client) expect(status int, method, path string, body any) response {
	c.e.t.Helper()
	r := c.do(method, path, body)
	if r.status != status {
		c.e.t.Fatalf("%s %s = %d %s, want %d", method, path, r.status, r.body, status)
	}
	return r
}

func (c *client) me() meJSON {
	c.e.t.Helper()
	var m meJSON
	c.expect(http.StatusOK, "GET", "/api/v1/me", nil).decode(c.e.t, &m)
	return m
}

func account(name, email string) accountRequest {
	return accountRequest{Name: name, Email: email, Password: "password123"}
}

// setUp completes first-run setup and returns the admin's client.
func (e *env) setUp() *client {
	e.t.Helper()
	c := e.client()
	c.expect(http.StatusCreated, "POST", "/api/v1/setup", account("Admin", "admin@example.com"))
	return c
}

// signUpMember creates a user through an invite and returns their client.
func (e *env) joinViaInvite(inviter *client, org, email string, role store.Role) *client {
	e.t.Helper()
	var created struct {
		URL string `json:"url"`
	}
	inviter.expect(http.StatusCreated, "POST", "/api/v1/organizations/"+org+"/invites",
		inviteRequest{Email: email, Role: role}).decode(e.t, &created)
	c := e.client()
	c.expect(http.StatusCreated, "POST", "/api/v1/invites/"+tokenOf(created.URL)+"/accept",
		acceptInviteRequest{Name: email, Password: "password123"})
	return c
}

func tokenOf(inviteURL string) string {
	return inviteURL[strings.LastIndex(inviteURL, "/")+1:]
}

func TestSetupFlow(t *testing.T) {
	e := newEnv(t)
	c := e.client()

	var inst map[string]any
	c.expect(http.StatusOK, "GET", "/api/v1/instance", nil).decode(t, &inst)
	if inst["needs_setup"] != true || inst["signup_enabled"] != false || inst["password_min_length"] != float64(8) {
		t.Fatalf("instance = %v", inst)
	}

	c.expect(http.StatusUnauthorized, "GET", "/api/v1/me", nil)

	r := c.expect(http.StatusBadRequest, "POST", "/api/v1/setup", accountRequest{Name: " ", Email: "nope", Password: "short"})
	var bad struct {
		Error Error `json:"error"`
	}
	r.decode(t, &bad)
	if bad.Error.Code != "invalid" || len(bad.Error.Fields) != 3 {
		t.Fatalf("validation error = %+v", bad.Error)
	}

	var me meJSON
	c.expect(http.StatusCreated, "POST", "/api/v1/setup", account("Admin", "Admin@Example.com")).decode(t, &me)
	if me.User.Email != "admin@example.com" || !me.User.IsSuperuser {
		t.Fatalf("user = %+v", me.User)
	}
	if len(me.Organizations) != 1 || me.Organizations[0].Slug != "default" || me.Organizations[0].Role != store.RoleOwner {
		t.Fatalf("organizations = %+v", me.Organizations)
	}
	if got := c.me(); got.User.ID != me.User.ID {
		t.Fatalf("session not started: %+v", got)
	}

	c.expect(http.StatusOK, "GET", "/api/v1/instance", nil).decode(t, &inst)
	if inst["needs_setup"] != false {
		t.Fatal("still needs setup")
	}
	if code := e.client().do("POST", "/api/v1/setup", account("Eve", "eve@example.com")).errorCode(t); code != "already_set_up" {
		t.Fatalf("second setup = %s", code)
	}
}

func TestSessionCookieAttributes(t *testing.T) {
	e := newEnv(t)
	r := e.client().expect(http.StatusCreated, "POST", "/api/v1/setup", account("Admin", "admin@example.com"))
	cookie := r.header.Get("Set-Cookie")
	for _, want := range []string{sessionCookie + "=", "Path=/", "HttpOnly", "SameSite=Lax"} {
		if !strings.Contains(cookie, want) {
			t.Errorf("Set-Cookie %q missing %q", cookie, want)
		}
	}
	if strings.Contains(cookie, "Secure") {
		t.Errorf("Secure cookie on an http public URL: %q", cookie)
	}
}

func TestLoginLogout(t *testing.T) {
	e := newEnv(t)
	e.setUp()
	c := e.client()

	if code := c.do("POST", "/api/v1/auth/login", loginRequest{Email: "admin@example.com", Password: "wrong-password"}).errorCode(t); code != "invalid_credentials" {
		t.Fatalf("wrong password = %s", code)
	}
	if code := c.do("POST", "/api/v1/auth/login", loginRequest{Email: "nobody@example.com", Password: "password123"}).errorCode(t); code != "invalid_credentials" {
		t.Fatalf("unknown email = %s", code)
	}

	c.expect(http.StatusOK, "POST", "/api/v1/auth/login", loginRequest{Email: "ADMIN@example.com", Password: "password123"})
	c.me()

	c.expect(http.StatusNoContent, "POST", "/api/v1/auth/logout", nil)
	c.expect(http.StatusUnauthorized, "GET", "/api/v1/me", nil)
	c.expect(http.StatusNoContent, "POST", "/api/v1/auth/logout", nil)
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t)
	e.setUp()
	c := e.client()
	bad := loginRequest{Email: "admin@example.com", Password: "wrong-password"}

	for range 5 {
		c.expect(http.StatusUnauthorized, "POST", "/api/v1/auth/login", bad)
	}
	r := c.expect(http.StatusTooManyRequests, "POST", "/api/v1/auth/login", loginRequest{Email: "admin@example.com", Password: "password123"})
	if r.header.Get("Retry-After") == "" {
		t.Fatal("missing Retry-After")
	}
	c.expect(http.StatusUnauthorized, "POST", "/api/v1/auth/login", loginRequest{Email: "other@example.com", Password: "x"})
}

func TestSessionExpiresAndSlides(t *testing.T) {
	e := newEnv(t)
	c := e.setUp()

	e.advance(50 * time.Minute)
	c.me()
	e.advance(50 * time.Minute)
	c.me()

	e.advance(61 * time.Minute)
	r := c.expect(http.StatusUnauthorized, "GET", "/api/v1/me", nil)
	if !strings.Contains(r.header.Get("Set-Cookie"), "Max-Age=0") {
		t.Fatalf("expired cookie not cleared: %q", r.header.Get("Set-Cookie"))
	}
}

func TestPasswordResetEndsSessions(t *testing.T) {
	e := newEnv(t)
	c := e.setUp()
	me := c.me()
	if err := e.store.ResetPassword(t.Context(), me.User.ID, "x"); err != nil {
		t.Fatal(err)
	}
	c.expect(http.StatusUnauthorized, "GET", "/api/v1/me", nil)
}

func TestSignup(t *testing.T) {
	closed := newEnv(t)
	closed.setUp()
	if code := closed.client().do("POST", "/api/v1/auth/signup", account("Bob", "bob@example.com")).errorCode(t); code != "signup_disabled" {
		t.Fatalf("closed signup = %s", code)
	}

	e := newEnv(t, func(c *config.Auth) { c.SignupEnabled = true })
	if code := e.client().do("POST", "/api/v1/auth/signup", account("Bob", "bob@example.com")).errorCode(t); code != "needs_setup" {
		t.Fatalf("signup before setup = %s", code)
	}
	e.setUp()

	c := e.client()
	var me meJSON
	c.expect(http.StatusCreated, "POST", "/api/v1/auth/signup", account("Bob", "bob@example.com")).decode(t, &me)
	if me.User.IsSuperuser || len(me.Organizations) != 1 || me.Organizations[0].Role != store.RoleOwner || me.Organizations[0].Slug == "default" {
		t.Fatalf("signed up = %+v", me)
	}
	r := e.client().do("POST", "/api/v1/auth/signup", account("Bob", "BOB@example.com"))
	var dup struct {
		Error Error `json:"error"`
	}
	r.decode(t, &dup)
	if r.status != http.StatusBadRequest || dup.Error.Fields["email"] == "" {
		t.Fatalf("duplicate signup = %d %s", r.status, r.body)
	}
}

func TestOrganizations(t *testing.T) {
	e := newEnv(t)
	admin := e.setUp()

	var org organizationJSON
	admin.expect(http.StatusCreated, "POST", "/api/v1/organizations", organizationRequest{Name: "Acme Inc."}).decode(t, &org)
	if org.Slug != "acme-inc" || org.Role != store.RoleOwner {
		t.Fatalf("org = %+v", org)
	}
	if n := len(admin.me().Organizations); n != 2 {
		t.Fatalf("organizations = %d", n)
	}

	admin.expect(http.StatusOK, "PATCH", "/api/v1/organizations/acme-inc", organizationRequest{Name: "Acme"}).decode(t, &org)
	if org.Name != "Acme" || org.Slug != "acme-inc" {
		t.Fatalf("renamed = %+v", org)
	}
	admin.expect(http.StatusBadRequest, "PATCH", "/api/v1/organizations/acme-inc", organizationRequest{Name: ""})
	for _, bad := range []string{"", "Acme", "-acme", "acme-", "a--b", "123", "acme inc"} {
		admin.expect(http.StatusBadRequest, "PATCH", "/api/v1/organizations/acme-inc", map[string]string{"slug": bad})
	}
	if r := admin.do("PATCH", "/api/v1/organizations/acme-inc", map[string]string{"slug": "default"}); r.status != http.StatusBadRequest || !strings.Contains(string(r.body), "already uses") {
		t.Fatalf("taken slug = %d %s", r.status, r.body)
	}
	admin.expect(http.StatusOK, "PATCH", "/api/v1/organizations/acme-inc", map[string]string{"slug": "acme"}).decode(t, &org)
	if org.Name != "Acme" || org.Slug != "acme" {
		t.Fatalf("new slug = %+v", org)
	}
	admin.expect(http.StatusNotFound, "GET", "/api/v1/organizations/acme-inc/members", nil)
	admin.expect(http.StatusOK, "GET", "/api/v1/organizations/acme/members", nil)

	member := e.joinViaInvite(admin, "acme", "member@example.com", store.RoleMember)
	member.expect(http.StatusForbidden, "POST", "/api/v1/organizations/acme/onboarding/complete", nil)
	if member.me().Organizations[0].OnboardingDone {
		t.Fatal("onboarding done before anyone completed it")
	}
	admin.expect(http.StatusNoContent, "POST", "/api/v1/organizations/acme/onboarding/complete", nil)
	if !member.me().Organizations[0].OnboardingDone {
		t.Fatal("onboarding not done for the rest of the organization")
	}
	member.expect(http.StatusForbidden, "PATCH", "/api/v1/organizations/acme", organizationRequest{Name: "Mine"})
	member.expect(http.StatusNotFound, "GET", "/api/v1/organizations/default/members", nil)
	member.expect(http.StatusNotFound, "GET", "/api/v1/organizations/missing/members", nil)
}

func TestOrganizationRetention(t *testing.T) {
	e := newEnv(t)
	admin := e.setUp()
	path := "/api/v1/organizations/default"
	if org := admin.me().Organizations[0]; org.RetentionDays != nil {
		t.Fatalf("new organization retention = %v, want the server default (null)", *org.RetentionDays)
	}

	var org organizationJSON
	admin.expect(http.StatusOK, "PATCH", path, map[string]any{"retention_days": 30}).decode(t, &org)
	if org.RetentionDays == nil || *org.RetentionDays != 30 {
		t.Fatalf("org = %+v", org)
	}
	// Other changes leave it alone; null goes back to the default.
	admin.expect(http.StatusOK, "PATCH", path, map[string]any{"name": "Renamed"}).decode(t, &org)
	if org.RetentionDays == nil || *org.RetentionDays != 30 || *admin.me().Organizations[0].RetentionDays != 30 {
		t.Fatalf("after rename = %+v", org)
	}
	admin.expect(http.StatusOK, "PATCH", path, map[string]any{"retention_days": nil}).decode(t, &org)
	if org.RetentionDays != nil || admin.me().Organizations[0].RetentionDays != nil {
		t.Fatalf("after reset = %+v", org)
	}
	for _, bad := range []any{0, -1, 3651, "30", 1.5} {
		if r := admin.do("PATCH", path, map[string]any{"retention_days": bad}); r.status != http.StatusBadRequest {
			t.Errorf("retention_days %v = %d %s", bad, r.status, r.body)
		}
	}

	member := e.joinViaInvite(admin, "default", "member@example.com", store.RoleMember)
	member.expect(http.StatusForbidden, "PATCH", path, map[string]any{"retention_days": 7})
}

func TestMemberRoles(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	ownerID := owner.me().User.ID
	admin := e.joinViaInvite(owner, "default", "admin@acme.test", store.RoleAdmin)
	member := e.joinViaInvite(owner, "default", "member@acme.test", store.RoleMember)
	adminID, memberID := admin.me().User.ID, member.me().User.ID
	path := func(id int64) string { return "/api/v1/organizations/default/members/" + itoa(id) }

	var members []memberJSON
	member.expect(http.StatusOK, "GET", "/api/v1/organizations/default/members", nil).decode(t, &members)
	if len(members) != 3 {
		t.Fatalf("members = %+v", members)
	}

	member.expect(http.StatusForbidden, "PATCH", path(adminID), memberRequest{Role: store.RoleMember})
	admin.expect(http.StatusForbidden, "PATCH", path(memberID), memberRequest{Role: store.RoleOwner})
	admin.expect(http.StatusForbidden, "PATCH", path(ownerID), memberRequest{Role: store.RoleMember})
	admin.expect(http.StatusForbidden, "DELETE", path(ownerID), nil)
	admin.expect(http.StatusBadRequest, "PATCH", path(memberID), memberRequest{Role: "boss"})
	admin.expect(http.StatusNotFound, "PATCH", "/api/v1/organizations/default/members/999", memberRequest{Role: store.RoleAdmin})

	var updated memberJSON
	admin.expect(http.StatusOK, "PATCH", path(memberID), memberRequest{Role: store.RoleAdmin}).decode(t, &updated)
	if updated.Role != store.RoleAdmin {
		t.Fatalf("updated = %+v", updated)
	}

	if code := owner.do("PATCH", path(ownerID), memberRequest{Role: store.RoleAdmin}).errorCode(t); code != "last_owner" {
		t.Fatalf("demote last owner = %s", code)
	}
	if code := owner.do("DELETE", path(ownerID), nil).errorCode(t); code != "last_owner" {
		t.Fatalf("last owner leaves = %s", code)
	}

	member.expect(http.StatusNoContent, "DELETE", path(memberID), nil)
	if n := len(member.me().Organizations); n != 0 {
		t.Fatalf("left member still has %d organizations", n)
	}
	owner.expect(http.StatusNoContent, "DELETE", path(adminID), nil)
}

func TestInvites(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	admin := e.joinViaInvite(owner, "default", "admin@acme.test", store.RoleAdmin)
	member := e.joinViaInvite(owner, "default", "member@acme.test", store.RoleMember)

	member.expect(http.StatusForbidden, "POST", "/api/v1/organizations/default/invites", inviteRequest{Email: "x@acme.test", Role: store.RoleMember})
	member.expect(http.StatusForbidden, "GET", "/api/v1/organizations/default/invites", nil)
	admin.expect(http.StatusForbidden, "POST", "/api/v1/organizations/default/invites", inviteRequest{Email: "x@acme.test", Role: store.RoleOwner})
	admin.expect(http.StatusBadRequest, "POST", "/api/v1/organizations/default/invites", inviteRequest{Email: "nope", Role: store.RoleMember})

	var created struct {
		Invite inviteJSON `json:"invite"`
		URL    string     `json:"url"`
	}
	admin.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/invites", inviteRequest{Email: "New@Acme.test", Role: store.RoleMember}).decode(t, &created)
	if !strings.HasPrefix(created.URL, "http://tracelet.test/invite/") || created.Invite.Email != "new@acme.test" || created.Invite.InvitedByName != "admin@acme.test" {
		t.Fatalf("created = %+v", created)
	}
	token := tokenOf(created.URL)

	var pending []inviteJSON
	admin.expect(http.StatusOK, "GET", "/api/v1/organizations/default/invites", nil).decode(t, &pending)
	if len(pending) != 1 || pending[0].Expired {
		t.Fatalf("pending = %+v", pending)
	}

	anon := e.client()
	var info map[string]any
	anon.expect(http.StatusOK, "GET", "/api/v1/invites/"+token, nil).decode(t, &info)
	if info["email"] != "new@acme.test" || info["user_exists"] != false || info["organization"].(map[string]any)["name"] != "Default" {
		t.Fatalf("invite info = %v", info)
	}
	anon.expect(http.StatusNotFound, "GET", "/api/v1/invites/not-a-token", nil)

	if code := member.do("POST", "/api/v1/invites/"+token+"/accept", nil).errorCode(t); code != "invite_email_mismatch" {
		t.Fatalf("accept as someone else = %s", code)
	}
	anon.expect(http.StatusBadRequest, "POST", "/api/v1/invites/"+token+"/accept", acceptInviteRequest{Name: "New", Password: "short"})

	anon.expect(http.StatusCreated, "POST", "/api/v1/invites/"+token+"/accept", acceptInviteRequest{Name: "New", Password: "password123"})
	if me := anon.me(); me.User.Email != "new@acme.test" || len(me.Organizations) != 1 || me.Organizations[0].Role != store.RoleMember {
		t.Fatalf("new user = %+v", me)
	}
	if code := e.client().do("POST", "/api/v1/invites/"+token+"/accept", acceptInviteRequest{Name: "X", Password: "password123"}).errorCode(t); code != "invite_invalid" {
		t.Fatalf("reused invite = %s", code)
	}
}

func TestInviteForExistingUser(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	other := e.client()
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations", organizationRequest{Name: "Second"})

	var created struct {
		Invite inviteJSON `json:"invite"`
		URL    string     `json:"url"`
	}
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/invites", inviteRequest{Email: "bob@example.com", Role: store.RoleMember}).decode(t, &created)
	bob := e.client()
	bob.expect(http.StatusCreated, "POST", "/api/v1/invites/"+tokenOf(created.URL)+"/accept", acceptInviteRequest{Name: "Bob", Password: "password123"})

	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/second/invites", inviteRequest{Email: "bob@example.com", Role: store.RoleAdmin}).decode(t, &created)
	token := tokenOf(created.URL)

	var info map[string]any
	other.expect(http.StatusOK, "GET", "/api/v1/invites/"+token, nil).decode(t, &info)
	if info["user_exists"] != true {
		t.Fatalf("invite info = %v", info)
	}
	if code := other.do("POST", "/api/v1/invites/"+token+"/accept", acceptInviteRequest{Name: "Bob", Password: "password123"}).errorCode(t); code != "login_required" {
		t.Fatalf("anonymous accept for existing user = %s", code)
	}

	bob.expect(http.StatusOK, "POST", "/api/v1/invites/"+token+"/accept", nil)
	if n := len(bob.me().Organizations); n != 2 {
		t.Fatalf("bob organizations = %d", n)
	}
}

func TestRevokeInvite(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	var created struct {
		Invite inviteJSON `json:"invite"`
		URL    string     `json:"url"`
	}
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/invites", inviteRequest{Email: "x@example.com", Role: store.RoleMember}).decode(t, &created)
	path := "/api/v1/organizations/default/invites/" + itoa(created.Invite.ID)
	owner.expect(http.StatusNoContent, "DELETE", path, nil)
	owner.expect(http.StatusNotFound, "DELETE", path, nil)
	e.client().expect(http.StatusNotFound, "GET", "/api/v1/invites/"+tokenOf(created.URL), nil)
}

func TestExpiredInvite(t *testing.T) {
	e := newEnv(t, func(c *config.Auth) { c.InviteTTL = 30 * time.Minute })
	owner := e.setUp()
	var created struct {
		URL string `json:"url"`
	}
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/invites", inviteRequest{Email: "x@example.com", Role: store.RoleMember}).decode(t, &created)
	e.advance(31 * time.Minute)

	var pending []inviteJSON
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/invites", nil).decode(t, &pending)
	if len(pending) != 1 || !pending[0].Expired {
		t.Fatalf("pending = %+v", pending)
	}
	e.client().expect(http.StatusNotFound, "GET", "/api/v1/invites/"+tokenOf(created.URL), nil)
}

func TestCrossOriginWritesAreRejected(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	r := c.do("POST", "/api/v1/setup", account("Eve", "eve@example.com"), "Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site")
	if r.status != http.StatusForbidden || r.errorCode(t) != "cross_origin" {
		t.Fatalf("cross-origin setup = %d %s", r.status, r.body)
	}
	c.expect(http.StatusOK, "GET", "/api/v1/instance", nil)
	c.expect(http.StatusCreated, "POST", "/api/v1/setup", account("Admin", "admin@example.com"))
}

func TestUnknownRouteAndBadJSON(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	if code := c.do("GET", "/api/v1/nope", nil).errorCode(t); code != "not_found" {
		t.Fatalf("unknown route = %s", code)
	}
	r := c.do("POST", "/api/v1/setup", map[string]string{"name": "A", "unexpected": "x"})
	if r.status != http.StatusBadRequest || r.errorCode(t) != "bad_request" {
		t.Fatalf("unknown field = %d %s", r.status, r.body)
	}
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestInviteRejectsExistingMembers(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	r := owner.do("POST", "/api/v1/organizations/default/invites", inviteRequest{Email: "ADMIN@example.com", Role: store.RoleMember})
	var body struct {
		Error Error `json:"error"`
	}
	r.decode(t, &body)
	if r.status != http.StatusBadRequest || body.Error.Fields["email"] == "" {
		t.Fatalf("invite existing member = %d %s", r.status, r.body)
	}
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations", organizationRequest{Name: "Other"})
	owner.expect(http.StatusBadRequest, "POST", "/api/v1/organizations/other/invites", inviteRequest{Email: "admin@example.com", Role: store.RoleMember})
}

func TestStoreConflictIs409(t *testing.T) {
	e := newEnv(t)
	rec := httptest.NewRecorder()
	e.api.writeErr(rec, httptest.NewRequest(http.MethodPost, "/", nil), fmt.Errorf("create: %w", store.ErrConflict))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"conflict"`) {
		t.Fatalf("conflict = %d %s", rec.Code, rec.Body.String())
	}
}

func TestProjects(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	admin := e.joinViaInvite(owner, "default", "admin@acme.test", store.RoleAdmin)
	member := e.joinViaInvite(owner, "default", "member@acme.test", store.RoleMember)
	const base = "/api/v1/organizations/default/projects"

	member.expect(http.StatusForbidden, "POST", base, createProjectRequest{Name: "Web", Platform: "javascript"})
	if code := admin.do("POST", base, createProjectRequest{Name: " ", Platform: "cobol"}).errorCode(t); code != "invalid" {
		t.Fatalf("invalid project = %s", code)
	}
	admin.expect(http.StatusBadRequest, "POST", base, createProjectRequest{Name: strings.Repeat("x", 33), Platform: "go"})
	admin.expect(http.StatusBadRequest, "POST", "/api/v1/organizations", organizationRequest{Name: strings.Repeat("x", 33)})

	var p projectJSON
	admin.expect(http.StatusCreated, "POST", base, createProjectRequest{Name: "Web App", Platform: "javascript"}).decode(t, &p)
	if p.Slug != "web-app" || p.Name != "Web App" || p.Platform != "javascript" {
		t.Fatalf("project = %+v", p)
	}
	path := base + "/" + p.Slug

	var list []projectJSON
	member.expect(http.StatusOK, "GET", base, nil).decode(t, &list)
	if len(list) != 1 || list[0].ID != p.ID {
		t.Fatalf("projects = %+v", list)
	}
	var withActivity []projectListJSON
	member.expect(http.StatusOK, "GET", base+"?activity=true", nil).decode(t, &withActivity)
	if len(withActivity) != 1 || withActivity[0].Activity24h == nil || *withActivity[0].Activity24h != (activityJSON{}) {
		t.Errorf("activity = %+v", withActivity)
	}
	member.expect(http.StatusOK, "GET", path, nil)
	member.expect(http.StatusNotFound, "GET", base+"/missing", nil)

	member.expect(http.StatusForbidden, "PATCH", path, map[string]string{"name": "Mine"})
	admin.expect(http.StatusBadRequest, "PATCH", path, map[string]string{"platform": "cobol"})
	admin.expect(http.StatusOK, "PATCH", path, map[string]string{"platform": "node"}).decode(t, &p)
	if p.Name != "Web App" || p.Platform != "node" {
		t.Fatalf("platform-only update = %+v", p)
	}
	admin.expect(http.StatusOK, "PATCH", path, map[string]string{"name": "Website"}).decode(t, &p)
	if p.Name != "Website" || p.Platform != "node" || p.Slug != "web-app" {
		t.Fatalf("rename = %+v", p)
	}

	var keys []projectKeyJSON
	admin.expect(http.StatusOK, "GET", path+"/keys", nil).decode(t, &keys)
	admin.expect(http.StatusCreated, "POST", base, createProjectRequest{Name: "API", Platform: "go"})
	admin.expect(http.StatusBadRequest, "PATCH", path, map[string]string{"slug": "api"})
	admin.expect(http.StatusBadRequest, "PATCH", path, map[string]string{"slug": "Web App"})
	admin.expect(http.StatusOK, "PATCH", path, map[string]string{"slug": "website"}).decode(t, &p)
	if p.Slug != "website" || p.Name != "Website" {
		t.Fatalf("new slug = %+v", p)
	}
	admin.expect(http.StatusNotFound, "GET", path, nil)
	path = base + "/website"
	var after []projectKeyJSON
	admin.expect(http.StatusOK, "GET", path+"/keys", nil).decode(t, &after)
	if len(after) != 1 || after[0].DSN != keys[0].DSN {
		t.Fatalf("DSN changed with the slug: %+v -> %+v", keys, after)
	}

	member.expect(http.StatusForbidden, "DELETE", path, nil)
	admin.expect(http.StatusNoContent, "DELETE", path, nil)
	admin.expect(http.StatusNotFound, "GET", path, nil)
}

func TestProjectKeys(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	member := e.joinViaInvite(owner, "default", "member@acme.test", store.RoleMember)
	var p projectJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects",
		createProjectRequest{Name: "API", Platform: "go"}).decode(t, &p)
	keysPath := "/api/v1/organizations/default/projects/api/keys"

	var keys []projectKeyJSON
	member.expect(http.StatusOK, "GET", keysPath, nil).decode(t, &keys)
	if len(keys) != 1 {
		t.Fatalf("keys = %+v", keys)
	}
	def := keys[0]
	wantDSN := "https://" + def.PublicKey + "@ingest.tracelet.test/" + itoa(p.ID)
	if def.Label != "Default" || !def.Active || def.DSN != wantDSN {
		t.Fatalf("default key = %+v, want DSN %s", def, wantDSN)
	}

	member.expect(http.StatusForbidden, "POST", keysPath, createProjectKeyRequest{Label: "Mine"})
	owner.expect(http.StatusBadRequest, "POST", keysPath, createProjectKeyRequest{Label: ""})
	owner.expect(http.StatusBadRequest, "POST", keysPath, createProjectKeyRequest{Label: strings.Repeat("x", 33)})
	var k projectKeyJSON
	owner.expect(http.StatusCreated, "POST", keysPath, createProjectKeyRequest{Label: "Staging"}).decode(t, &k)
	if k.Label != "Staging" || !k.Active || k.PublicKey == def.PublicKey {
		t.Fatalf("new key = %+v", k)
	}
	keyPath := keysPath + "/" + itoa(k.ID)

	member.expect(http.StatusForbidden, "PATCH", keyPath, map[string]bool{"is_active": false})
	owner.expect(http.StatusOK, "PATCH", keyPath, map[string]bool{"is_active": false}).decode(t, &k)
	if k.Active || k.Label != "Staging" {
		t.Fatalf("disabled key = %+v", k)
	}
	owner.expect(http.StatusOK, "PATCH", keyPath, map[string]string{"label": "Old staging"}).decode(t, &k)
	if k.Active || k.Label != "Old staging" {
		t.Fatalf("renamed key = %+v", k)
	}
	owner.expect(http.StatusNotFound, "PATCH", keysPath+"/abc", map[string]bool{"is_active": true})
	if n := e.keyChanges.Load(); n != 2 {
		t.Errorf("KeysChanged called %d times after 2 key updates", n)
	}

	member.expect(http.StatusForbidden, "DELETE", keyPath, nil)
	owner.expect(http.StatusNoContent, "DELETE", keyPath, nil)
	owner.expect(http.StatusNotFound, "DELETE", keyPath, nil)
	if n := e.keyChanges.Load(); n != 3 {
		t.Errorf("KeysChanged called %d times after a delete", n)
	}
}

func TestProjectKeyRateLimit(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	member := e.joinViaInvite(owner, "default", "member@acme.test", store.RoleMember)
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects",
		createProjectRequest{Name: "API", Platform: "go"})
	keysPath := "/api/v1/organizations/default/projects/api/keys"
	var keys []projectKeyJSON
	owner.expect(http.StatusOK, "GET", keysPath, nil).decode(t, &keys)
	if keys[0].RateLimit != nil {
		t.Fatalf("new key rate limit = %+v", keys[0].RateLimit)
	}
	keyPath := keysPath + "/" + itoa(keys[0].ID)

	limit := map[string]any{"rate_limit": map[string]int{"count": 1000, "window_seconds": 3600}}
	member.expect(http.StatusForbidden, "PATCH", keyPath, limit)
	var k projectKeyJSON
	owner.expect(http.StatusOK, "PATCH", keyPath, limit).decode(t, &k)
	if k.RateLimit == nil || *k.RateLimit != (rateLimitJSON{Count: 1000, WindowSeconds: 3600}) {
		t.Fatalf("rate limit = %+v", k.RateLimit)
	}

	// Fields left out keep their value; null clears the limit.
	owner.expect(http.StatusOK, "PATCH", keyPath, map[string]string{"label": "Main"}).decode(t, &k)
	if k.RateLimit == nil || k.Label != "Main" {
		t.Fatalf("label-only update = %+v", k)
	}
	owner.expect(http.StatusOK, "PATCH", keyPath, map[string]any{"rate_limit": nil}).decode(t, &k)
	if k.RateLimit != nil {
		t.Fatalf("cleared rate limit = %+v", k.RateLimit)
	}

	telemetry := map[string]any{
		"span_rate_limit": map[string]int{"count": 50000, "window_seconds": 60},
		"log_rate_limit":  map[string]int{"count": 9000, "window_seconds": 60},
	}
	owner.expect(http.StatusOK, "PATCH", keyPath, telemetry).decode(t, &k)
	if k.SpanRateLimit == nil || k.SpanRateLimit.Count != 50000 || k.LogRateLimit == nil || k.LogRateLimit.Count != 9000 || k.RateLimit != nil {
		t.Fatalf("telemetry limits = %+v", k)
	}
	owner.expect(http.StatusBadRequest, "PATCH", keyPath, map[string]any{"log_rate_limit": map[string]int{"count": 0, "window_seconds": 60}})

	for name, body := range map[string]map[string]any{
		"zero count":      {"rate_limit": map[string]int{"count": 0, "window_seconds": 60}},
		"huge count":      {"rate_limit": map[string]int{"count": 2_000_000_000, "window_seconds": 60}},
		"zero window":     {"rate_limit": map[string]int{"count": 10, "window_seconds": 0}},
		"window too long": {"rate_limit": map[string]int{"count": 10, "window_seconds": 86401}},
		"not an object":   {"rate_limit": "lots"},
	} {
		if r := owner.do("PATCH", keyPath, body); r.status != http.StatusBadRequest {
			t.Errorf("%s: status %d %s", name, r.status, r.body)
		}
	}
	var fields struct {
		Error Error `json:"error"`
	}
	owner.do("PATCH", keyPath, map[string]any{"rate_limit": map[string]int{"count": 0, "window_seconds": 0}}).decode(t, &fields)
	if fields.Error.Fields["rate_limit.count"] == "" || fields.Error.Fields["rate_limit.window_seconds"] == "" {
		t.Errorf("field errors = %+v", fields.Error.Fields)
	}
	owner.expect(http.StatusOK, "GET", keysPath, nil).decode(t, &keys)
	if keys[0].RateLimit != nil {
		t.Errorf("rejected updates changed the key: %+v", keys[0].RateLimit)
	}
}

func TestProjectEventStats(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	var p projectJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects",
		createProjectRequest{Name: "API", Platform: "go"}).decode(t, &p)
	if p.ReceivedEvents != 0 || p.FirstEventAt != nil || p.LastEventAt != nil {
		t.Fatalf("new project = %+v", p)
	}
	raw := owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/api", nil)
	if !bytes.Contains(raw.body, []byte(`"first_event_at":null`)) {
		t.Errorf("first_event_at should be null before any event: %s", raw.body)
	}

	at := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	err := e.store.EnqueueEvents(t.Context(), []store.QueuedEvent{
		{ProjectID: p.ID, Kind: store.KindSentryEvent, EventID: "a", Payload: []byte("{}"), ReceivedAt: at},
		{ProjectID: p.ID, Kind: store.KindSentryEvent, EventID: "b", Payload: []byte("{}"), ReceivedAt: at.Add(time.Minute)},
	})
	if err != nil {
		t.Fatal(err)
	}
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/api", nil).decode(t, &p)
	if p.ReceivedEvents != 2 || !p.FirstEventAt.Equal(at) || !p.LastEventAt.Equal(at.Add(time.Minute)) {
		t.Fatalf("project after events = %+v", p)
	}
	var list []projectJSON
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects", nil).decode(t, &list)
	if list[0].ReceivedEvents != 2 {
		t.Errorf("list = %+v", list)
	}

	before := e.keyChanges.Load()
	owner.expect(http.StatusNoContent, "DELETE", "/api/v1/organizations/default/projects/api", nil)
	if e.keyChanges.Load() != before+1 {
		t.Error("deleting a project must drop its cached keys")
	}
}

func TestProjectsStayInTheirOrganization(t *testing.T) {
	e := newEnv(t, func(c *config.Auth) { c.SignupEnabled = true })
	owner := e.setUp()
	outsider := e.client()
	outsider.expect(http.StatusCreated, "POST", "/api/v1/auth/signup", account("Eve", "eve@example.com"))
	var eveOrg string
	for _, o := range outsider.me().Organizations {
		eveOrg = o.Slug
	}

	var p projectJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects",
		createProjectRequest{Name: "API", Platform: "go"}).decode(t, &p)
	var keys []projectKeyJSON
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/api/keys", nil).decode(t, &keys)

	outsider.expect(http.StatusNotFound, "GET", "/api/v1/organizations/default/projects", nil)
	outsider.expect(http.StatusNotFound, "GET", "/api/v1/organizations/default/projects/api/keys", nil)
	outsider.expect(http.StatusNotFound, "GET", "/api/v1/organizations/"+eveOrg+"/projects/api", nil)
	outsider.expect(http.StatusCreated, "POST", "/api/v1/organizations/"+eveOrg+"/projects",
		createProjectRequest{Name: "API", Platform: "go"})
	outsider.expect(http.StatusNotFound, "DELETE",
		"/api/v1/organizations/"+eveOrg+"/projects/api/keys/"+itoa(keys[0].ID), nil)
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/api", nil)
}

func TestUnchangedFieldsAreNotRechecked(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	const base = "/api/v1/organizations/default/projects"
	var p projectJSON
	owner.expect(http.StatusCreated, "POST", base, createProjectRequest{Name: "2024", Platform: "go"}).decode(t, &p)
	if p.Slug != "project-2024" {
		t.Fatalf("digits-only name slug = %q", p.Slug)
	}

	legacy := "a-slug-from-before-the-length-limit-existed"
	if err := e.store.UpdateProject(t.Context(), p.ID, p.Name, legacy, p.Platform); err != nil {
		t.Fatal(err)
	}
	owner.expect(http.StatusOK, "PATCH", base+"/"+legacy,
		map[string]string{"name": "Renamed", "slug": legacy, "platform": "node"}).decode(t, &p)
	if p.Name != "Renamed" || p.Slug != legacy || p.Platform != "node" {
		t.Fatalf("update with unchanged legacy slug = %+v", p)
	}
	owner.expect(http.StatusBadRequest, "PATCH", base+"/"+legacy, map[string]string{"slug": legacy + "-x"})
}

func TestProjectScrubbing(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	var p projectJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", createProjectRequest{Name: "Web", Platform: "javascript"}).decode(t, &p)
	if !p.ScrubData {
		t.Fatal("a new project is answered as not scrubbing")
	}
	path := "/api/v1/organizations/default/projects/web"
	owner.expect(http.StatusOK, "GET", path, nil).decode(t, &p)
	if !p.ScrubData {
		t.Fatal("a new project does not scrub")
	}
	before := e.keyChanges.Load()
	owner.expect(http.StatusOK, "PATCH", path, map[string]bool{"scrub_data": false}).decode(t, &p)
	if p.ScrubData || e.keyChanges.Load() == before {
		t.Fatalf("scrub_data = %v, key changes %d", p.ScrubData, e.keyChanges.Load()-before)
	}
	owner.expect(http.StatusOK, "GET", path, nil).decode(t, &p)
	if p.ScrubData {
		t.Fatal("turning scrubbing off was not saved")
	}
}
