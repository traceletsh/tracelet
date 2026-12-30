package store_test

import (
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/db/dbtest"
	"github.com/traceletsh/tracelet/internal/store"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	return store.New(dbtest.Open(t))
}

func mustUser(t *testing.T, s *store.Store, email string) store.User {
	t.Helper()
	u, err := s.CreateUser(t.Context(), store.NewUser{Email: email, Name: email, PasswordHash: "x"})
	if err != nil {
		t.Fatalf("create user %s: %v", email, err)
	}
	return u
}

func TestUsers(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()

	u, err := s.CreateUser(ctx, store.NewUser{Email: " Ada@Example.com ", Name: "Ada", PasswordHash: "h", IsSuperuser: true})
	if err != nil {
		t.Fatal(err)
	}
	if u.ID == 0 || u.Email != "ada@example.com" || !u.IsSuperuser || u.LastLoginAt != nil {
		t.Fatalf("created user = %+v", u)
	}

	if _, err := s.CreateUser(ctx, store.NewUser{Email: "ADA@example.com", Name: "x", PasswordHash: "h"}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate email err = %v, want ErrConflict", err)
	}

	got, err := s.UserByEmail(ctx, "ADA@EXAMPLE.COM")
	if err != nil || got.ID != u.ID {
		t.Fatalf("UserByEmail = %+v, %v", got, err)
	}
	if _, err := s.UserByID(ctx, 9999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing user err = %v", err)
	}

	if err := s.RecordLogin(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.UserByID(ctx, u.ID); got.LastLoginAt == nil {
		t.Fatal("last login not recorded")
	}

	if n, err := s.CountUsers(ctx); err != nil || n != 1 {
		t.Fatalf("CountUsers = %d, %v", n, err)
	}
}

func TestSetupRunsOnce(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()

	if needs, err := s.NeedsSetup(ctx); err != nil || !needs {
		t.Fatalf("NeedsSetup = %v, %v", needs, err)
	}

	u, o, err := s.Setup(ctx, store.NewUser{Email: "admin@example.com", Name: "Admin", PasswordHash: "h", IsSuperuser: true})
	if err != nil {
		t.Fatal(err)
	}
	if o.Name != store.DefaultOrganizationName || o.Slug != "default" {
		t.Fatalf("org = %+v", o)
	}
	ms, err := s.Memberships(ctx, u.ID)
	if err != nil || len(ms) != 1 || ms[0].Role != store.RoleOwner || ms[0].ID != o.ID {
		t.Fatalf("memberships = %+v, %v", ms, err)
	}

	if needs, _ := s.NeedsSetup(ctx); needs {
		t.Fatal("still needs setup")
	}
	if _, _, err := s.Setup(ctx, store.NewUser{Email: "b@example.com", Name: "B", PasswordHash: "h"}); !errors.Is(err, store.ErrAlreadySetUp) {
		t.Fatalf("second setup err = %v", err)
	}
}

func TestConcurrentSetupCreatesOneUser(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()

	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		successes int
	)
	for i := range 8 {
		wg.Go(func() {
			_, _, err := s.Setup(ctx, store.NewUser{
				Email: "admin" + string(rune('a'+i)) + "@example.com", Name: "A", PasswordHash: "h",
			})
			switch {
			case err == nil:
				mu.Lock()
				successes++
				mu.Unlock()
			case !errors.Is(err, store.ErrAlreadySetUp):
				t.Errorf("setup: %v", err)
			}
		})
	}
	wg.Wait()

	if successes != 1 {
		t.Fatalf("%d setups succeeded, want 1", successes)
	}
	if n, _ := s.CountUsers(ctx); n != 1 {
		t.Fatalf("users = %d, want 1", n)
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"Default":        "default",
		"  Acme, Inc.  ": "acme-inc",
		"Ünïcode Ørg":    "n-code-rg",
		"!!!":            "org",
		"2024":           "org-2024",
		"a-very-long-name-that-goes-on-and-on-forever-and-ever": "a-very-long-name-that-goes-on-an",
	} {
		if got := store.Slugify(in, "org"); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOrganizationsGetUniqueSlugs(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	u := mustUser(t, s, "a@example.com")

	first, err := s.CreateOrganization(ctx, "Acme", u.ID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.CreateOrganization(ctx, "ACME", u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if first.Slug != "acme" || second.Slug == "acme" || len(second.Slug) != len("acme-")+6 {
		t.Fatalf("slugs = %q, %q", first.Slug, second.Slug)
	}
	long := "An organization with a rather long name"
	for range 2 {
		o, err := s.CreateOrganization(ctx, long, u.ID)
		if err != nil || len(o.Slug) > store.MaxSlugLength {
			t.Fatalf("long name slug = %q, %v", o.Slug, err)
		}
	}

	ms, err := s.Memberships(ctx, u.ID)
	if err != nil || len(ms) != 4 {
		t.Fatalf("memberships = %+v, %v", ms, err)
	}

	if err := s.UpdateOrganization(ctx, store.Organization{ID: first.ID, Name: "Acme Corp", Slug: "acme-corp"}); err != nil {
		t.Fatal(err)
	}
	m, err := s.Membership(ctx, "acme-corp", u.ID)
	if err != nil || m.Name != "Acme Corp" || m.Role != store.RoleOwner {
		t.Fatalf("membership = %+v, %v", m, err)
	}
	if m.OnboardingCompletedAt != nil {
		t.Fatalf("new organization has onboarding completed: %+v", m)
	}
	if err := s.CompleteOnboarding(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	m, _ = s.Membership(ctx, "acme-corp", u.ID)
	done := m.OnboardingCompletedAt
	if done == nil {
		t.Fatal("onboarding not completed")
	}
	s.SetClock(func() time.Time { return done.Add(time.Hour) })
	if err := s.CompleteOnboarding(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	if m, _ = s.Membership(ctx, "acme-corp", u.ID); !m.OnboardingCompletedAt.Equal(*done) {
		t.Fatalf("completing again moved the time: %v -> %v", done, m.OnboardingCompletedAt)
	}
	if _, err := s.Membership(ctx, "acme", u.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("old slug err = %v", err)
	}
	if err := s.UpdateOrganization(ctx, store.Organization{ID: second.ID, Name: "ACME", Slug: "acme-corp"}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("taken slug err = %v", err)
	}
}

func TestMembershipHidesOtherOrganizations(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	owner := mustUser(t, s, "owner@example.com")
	stranger := mustUser(t, s, "stranger@example.com")
	o, _ := s.CreateOrganization(ctx, "Acme", owner.ID)

	if _, err := s.Membership(ctx, o.Slug, stranger.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("non-member err = %v", err)
	}
	if _, err := s.Membership(ctx, "nope", owner.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing org err = %v", err)
	}
}

func TestLastOwnerIsProtected(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	owner := mustUser(t, s, "owner@example.com")
	other := mustUser(t, s, "other@example.com")
	o, _ := s.CreateOrganization(ctx, "Acme", owner.ID)

	if err := s.SetMemberRole(ctx, o.ID, owner.ID, store.RoleAdmin); !errors.Is(err, store.ErrLastOwner) {
		t.Fatalf("demote last owner err = %v", err)
	}
	if err := s.RemoveMember(ctx, o.ID, owner.ID); !errors.Is(err, store.ErrLastOwner) {
		t.Fatalf("remove last owner err = %v", err)
	}

	if err := s.AddMember(ctx, o.ID, other.ID, store.RoleMember); err != nil {
		t.Fatal(err)
	}
	if err := s.AddMember(ctx, o.ID, other.ID, store.RoleMember); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate member err = %v", err)
	}
	if err := s.SetMemberRole(ctx, o.ID, other.ID, store.RoleOwner); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveMember(ctx, o.ID, owner.ID); err != nil {
		t.Fatalf("remove one of two owners: %v", err)
	}
	if err := s.RemoveMember(ctx, o.ID, owner.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("remove non-member err = %v", err)
	}

	members, err := s.Members(ctx, o.ID)
	if err != nil || len(members) != 1 || members[0].UserID != other.ID || members[0].Role != store.RoleOwner {
		t.Fatalf("members = %+v, %v", members, err)
	}
}

func TestConcurrentDemotionsKeepAnOwner(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	a := mustUser(t, s, "a@example.com")
	b := mustUser(t, s, "b@example.com")
	o, _ := s.CreateOrganization(ctx, "Acme", a.ID)
	if err := s.AddMember(ctx, o.ID, b.ID, store.RoleOwner); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for _, id := range []int64{a.ID, b.ID} {
		wg.Go(func() {
			if err := s.SetMemberRole(ctx, o.ID, id, store.RoleMember); err != nil && !errors.Is(err, store.ErrLastOwner) {
				t.Errorf("demote: %v", err)
			}
		})
	}
	wg.Wait()

	members, _ := s.Members(ctx, o.ID)
	owners := 0
	for _, m := range members {
		if m.Role == store.RoleOwner {
			owners++
		}
	}
	if owners != 1 {
		t.Fatalf("owners = %d, want 1", owners)
	}
}

func TestSessions(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	u := mustUser(t, s, "a@example.com")
	now := time.Now().UTC().Truncate(time.Millisecond)
	s.SetClock(func() time.Time { return now })

	live := store.Session{ID: "live", UserID: u.ID, CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(time.Hour), IP: "1.2.3.4", UserAgent: "test"}
	dead := store.Session{ID: "dead", UserID: u.ID, CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(-time.Second)}
	for _, sess := range []store.Session{live, dead} {
		if err := s.CreateSession(ctx, sess); err != nil {
			t.Fatal(err)
		}
	}

	got, gotUser, err := s.SessionUser(ctx, "live")
	if err != nil || got != live || gotUser.ID != u.ID {
		t.Fatalf("SessionUser = %+v, %+v, %v", got, gotUser, err)
	}

	later := now.Add(time.Minute)
	if err := s.TouchSession(ctx, "live", later, later.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := s.SessionUser(ctx, "live"); !got.LastSeenAt.Equal(later) {
		t.Fatalf("last seen = %v, want %v", got.LastSeenAt, later)
	}

	if n, err := s.DeleteExpiredSessions(ctx); err != nil || n != 1 {
		t.Fatalf("DeleteExpiredSessions = %d, %v", n, err)
	}
	if _, _, err := s.SessionUser(ctx, "dead"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expired session err = %v", err)
	}

	if err := s.ResetPassword(ctx, u.ID, "new"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SessionUser(ctx, "live"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("session survived password reset: %v", err)
	}
}

func TestInvites(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	owner := mustUser(t, s, "owner@example.com")
	o, _ := s.CreateOrganization(ctx, "Acme", owner.ID)
	expires := time.Now().Add(time.Hour)

	first, err := s.CreateInvite(ctx, store.NewInvite{OrganizationID: o.ID, Email: "New@Example.com", Role: store.RoleAdmin, TokenHash: "t1", InvitedBy: owner.ID, ExpiresAt: expires})
	if err != nil {
		t.Fatal(err)
	}
	if first.Email != "new@example.com" || first.InvitedByName != owner.Name || first.ExpiresAt.Location() != time.UTC {
		t.Fatalf("invite = %+v", first)
	}

	if _, err := s.CreateInvite(ctx, store.NewInvite{OrganizationID: o.ID, Email: "new@example.com", Role: store.RoleMember, TokenHash: "t2", InvitedBy: owner.ID, ExpiresAt: expires}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.InviteByToken(ctx, "t1"); !errors.Is(err, store.ErrInviteInvalid) {
		t.Fatalf("replaced invite still valid: %v", err)
	}
	pending, err := s.PendingInvites(ctx, o.ID)
	if err != nil || len(pending) != 1 || pending[0].Role != store.RoleMember {
		t.Fatalf("pending = %+v, %v", pending, err)
	}

	u, org, err := s.AcceptInviteAsNewUser(ctx, "t2", store.NewUser{Name: "New", PasswordHash: "h"})
	if err != nil {
		t.Fatal(err)
	}
	if u.Email != "new@example.com" || org.ID != o.ID {
		t.Fatalf("accepted as %+v into %+v", u, org)
	}
	if m, err := s.Membership(ctx, o.Slug, u.ID); err != nil || m.Role != store.RoleMember {
		t.Fatalf("membership = %+v, %v", m, err)
	}
	if _, err := s.AcceptInvite(ctx, "t2", owner.ID); !errors.Is(err, store.ErrInviteInvalid) {
		t.Fatalf("reused invite err = %v", err)
	}
	if pending, _ := s.PendingInvites(ctx, o.ID); len(pending) != 0 {
		t.Fatalf("accepted invite still pending: %+v", pending)
	}
}

func TestInviteForExistingMemberKeepsRole(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	owner := mustUser(t, s, "owner@example.com")
	o, _ := s.CreateOrganization(ctx, "Acme", owner.ID)

	if _, err := s.CreateInvite(ctx, store.NewInvite{OrganizationID: o.ID, Email: owner.Email, Role: store.RoleMember, TokenHash: "t", InvitedBy: owner.ID, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcceptInvite(ctx, "t", owner.ID); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.Membership(ctx, o.Slug, owner.ID); m.Role != store.RoleOwner {
		t.Fatalf("role = %s, want owner", m.Role)
	}
}

func TestExpiredAndRevokedInvites(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	owner := mustUser(t, s, "owner@example.com")
	o, _ := s.CreateOrganization(ctx, "Acme", owner.ID)

	if _, err := s.CreateInvite(ctx, store.NewInvite{OrganizationID: o.ID, Email: "late@example.com", Role: store.RoleMember, TokenHash: "old", InvitedBy: owner.ID, ExpiresAt: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcceptInvite(ctx, "old", owner.ID); !errors.Is(err, store.ErrInviteInvalid) {
		t.Fatalf("expired invite err = %v", err)
	}

	inv, err := s.CreateInvite(ctx, store.NewInvite{OrganizationID: o.ID, Email: "gone@example.com", Role: store.RoleMember, TokenHash: "gone", InvitedBy: owner.ID, ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteInvite(ctx, o.ID, inv.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteInvite(ctx, o.ID, inv.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second delete err = %v", err)
	}
	if _, _, err := s.InviteByToken(ctx, "gone"); !errors.Is(err, store.ErrInviteInvalid) {
		t.Fatalf("revoked invite err = %v", err)
	}
}

func TestInvitesFollowTheInvitersRights(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	owner := mustUser(t, s, "owner@example.com")
	admin := mustUser(t, s, "admin@example.com")
	o, _ := s.CreateOrganization(ctx, "Acme", owner.ID)
	if err := s.AddMember(ctx, o.ID, admin.ID, store.RoleOwner); err != nil {
		t.Fatal(err)
	}
	invite := func(email string, role store.Role, by int64) {
		t.Helper()
		_, err := s.CreateInvite(ctx, store.NewInvite{OrganizationID: o.ID, Email: email, Role: role, TokenHash: email, InvitedBy: by, ExpiresAt: time.Now().Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
	}
	pendingEmails := func() []string {
		t.Helper()
		invs, err := s.PendingInvites(ctx, o.ID)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, inv := range invs {
			out = append(out, inv.Email)
		}
		return out
	}

	invite("o@example.com", store.RoleOwner, admin.ID)
	invite("a@example.com", store.RoleAdmin, admin.ID)
	invite("m@example.com", store.RoleMember, admin.ID)
	invite("keep@example.com", store.RoleOwner, owner.ID)

	if err := s.SetMemberRole(ctx, o.ID, admin.ID, store.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if got := len(pendingEmails()); got != 3 {
		t.Fatalf("after demotion to admin: %v", pendingEmails())
	}
	if _, _, err := s.InviteByToken(ctx, "o@example.com"); !errors.Is(err, store.ErrInviteInvalid) {
		t.Fatalf("owner invite from an admin still valid: %v", err)
	}

	if err := s.RemoveMember(ctx, o.ID, admin.ID); err != nil {
		t.Fatal(err)
	}
	if got := pendingEmails(); len(got) != 1 || got[0] != "keep@example.com" {
		t.Fatalf("after removal: %v", got)
	}
}

func TestProjects(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	owner := mustUser(t, s, "owner@example.com")
	acme, err := s.CreateOrganization(ctx, "Acme", owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateOrganization(ctx, "Other", owner.ID)
	if err != nil {
		t.Fatal(err)
	}

	web, err := s.CreateProject(ctx, acme.ID, "Web App", "javascript")
	if err != nil {
		t.Fatal(err)
	}
	if web.ID == 0 || web.Slug != "web-app" || web.Platform != "javascript" {
		t.Fatalf("project = %+v", web)
	}
	dup, err := s.CreateProject(ctx, acme.ID, "web app", "node")
	if err != nil || dup.Slug == web.Slug {
		t.Fatalf("second project = %+v, %v", dup, err)
	}
	elsewhere, err := s.CreateProject(ctx, other.ID, "Web App", "go")
	if err != nil || elsewhere.Slug != "web-app" {
		t.Fatalf("same name in another organization = %+v, %v", elsewhere, err)
	}
	if p, err := s.CreateProject(ctx, acme.ID, "???", "other"); err != nil || p.Slug != "project" {
		t.Fatalf("unsluggable name = %+v, %v", p, err)
	}

	projects, err := s.Projects(ctx, acme.ID)
	if err != nil || len(projects) != 3 {
		t.Fatalf("Projects = %+v, %v", projects, err)
	}
	if _, err := s.ProjectBySlug(ctx, other.ID, dup.Slug); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("project from another organization err = %v", err)
	}

	if err := s.UpdateProject(ctx, web.ID, "Website", "website", "python"); err != nil {
		t.Fatal(err)
	}
	got, err := s.ProjectBySlug(ctx, acme.ID, "website")
	if err != nil || got.ID != web.ID || got.Name != "Website" || got.Platform != "python" {
		t.Fatalf("updated = %+v, %v", got, err)
	}
	if err := s.UpdateProject(ctx, web.ID, "Website", dup.Slug, "python"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("taken slug err = %v", err)
	}
	if err := s.UpdateProject(ctx, web.ID, "Website", "web-app", "python"); err != nil {
		t.Fatal(err)
	}

	keys, err := s.ProjectKeys(ctx, web.ID)
	if err != nil || len(keys) != 1 {
		t.Fatalf("keys = %+v, %v", keys, err)
	}
	if k := keys[0]; k.Label != store.DefaultProjectKeyLabel || !k.Active || len(k.PublicKey) != 32 {
		t.Fatalf("default key = %+v", k)
	}

	if err := s.DeleteProject(ctx, web.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProjectBySlug(ctx, acme.ID, "web-app"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted project err = %v", err)
	}
	if keys, _ := s.ProjectKeys(ctx, web.ID); len(keys) != 0 {
		t.Fatalf("keys of a deleted project = %+v", keys)
	}
	if err := s.DeleteProject(ctx, web.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second delete err = %v", err)
	}
}

func TestProjectKeys(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	owner := mustUser(t, s, "owner@example.com")
	org, err := s.CreateOrganization(ctx, "Acme", owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.CreateProject(ctx, org.ID, "API", "go")
	if err != nil {
		t.Fatal(err)
	}
	q, err := s.CreateProject(ctx, org.ID, "Worker", "go")
	if err != nil {
		t.Fatal(err)
	}

	k, err := s.CreateProjectKey(ctx, p.ID, "Staging")
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := s.ProjectKeys(ctx, p.ID)
	if len(keys) != 2 || keys[1].ID != k.ID || keys[0].PublicKey == k.PublicKey {
		t.Fatalf("keys = %+v", keys)
	}

	if k.RateLimit != nil {
		t.Fatalf("new key rate limit = %+v", k.RateLimit)
	}
	k.Label, k.Active = "Staging (old)", false
	k.RateLimit = &store.RateLimit{Count: 100, Window: time.Hour}
	if err := s.UpdateProjectKey(ctx, k); err != nil {
		t.Fatal(err)
	}
	got, err := s.ProjectKey(ctx, p.ID, k.ID)
	if err != nil || got.Label != "Staging (old)" || got.Active || got.PublicKey != k.PublicKey ||
		got.RateLimit == nil || *got.RateLimit != (store.RateLimit{Count: 100, Window: time.Hour}) {
		t.Fatalf("updated key = %+v, %v", got, err)
	}
	got.RateLimit = nil
	if err := s.UpdateProjectKey(ctx, got); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ProjectKey(ctx, p.ID, k.ID); got.RateLimit != nil {
		t.Fatalf("cleared rate limit = %+v", got.RateLimit)
	}

	if _, err := s.ProjectKey(ctx, q.ID, k.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("key through another project err = %v", err)
	}
	moved := k
	moved.ProjectID = q.ID
	if err := s.UpdateProjectKey(ctx, moved); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("update through another project err = %v", err)
	}
	if err := s.DeleteProjectKey(ctx, q.ID, k.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete through another project err = %v", err)
	}
	if err := s.DeleteProjectKey(ctx, p.ID, k.ID); err != nil {
		t.Fatal(err)
	}
	if keys, _ := s.ProjectKeys(ctx, p.ID); len(keys) != 1 {
		t.Fatalf("keys after delete = %+v", keys)
	}
}

func TestIngestKey(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	owner := mustUser(t, s, "owner@example.com")
	org, _ := s.CreateOrganization(ctx, "Acme", owner.ID)
	p, err := s.CreateProject(ctx, org.ID, "API", "go")
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := s.ProjectKeys(ctx, p.ID)
	k := keys[0]

	got, err := s.IngestKey(ctx, k.PublicKey)
	if err != nil || got != (store.IngestKey{ID: k.ID, ProjectID: p.ID, Active: true, Scrub: true}) {
		t.Fatalf("IngestKey = %+v, %v", got, err)
	}

	k.Active = false
	k.RateLimit = &store.RateLimit{Count: 10, Window: time.Minute}
	k.SpanRateLimit = &store.RateLimit{Count: 20, Window: time.Hour}
	if err := s.UpdateProjectKey(ctx, k); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProjectScrubbing(ctx, p.ID, false); err != nil {
		t.Fatal(err)
	}
	got, err = s.IngestKey(ctx, k.PublicKey)
	if err != nil || got.Active || got.RateLimit == nil || *got.RateLimit != *k.RateLimit ||
		got.SpanRateLimit == nil || *got.SpanRateLimit != *k.SpanRateLimit || got.LogRateLimit != nil || got.Scrub {
		t.Fatalf("updated IngestKey = %+v, %v", got, err)
	}
	if scrubbing, err := s.ProjectsScrubbing(ctx, []int64{p.ID, 999}); err != nil || len(scrubbing) != 1 || scrubbing[p.ID] {
		t.Fatalf("ProjectsScrubbing = %v, %v", scrubbing, err)
	}

	if _, err := s.IngestKey(ctx, "0000"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown key err = %v", err)
	}
}

func TestEnqueueEvents(t *testing.T) {
	d := dbtest.Open(t)
	s := store.New(d)
	ctx := t.Context()
	owner := mustUser(t, s, "owner@example.com")
	org, _ := s.CreateOrganization(ctx, "Acme", owner.ID)
	api, _ := s.CreateProject(ctx, org.ID, "API", "go")
	web, _ := s.CreateProject(ctx, org.ID, "Web", "javascript")
	gone, _ := s.CreateProject(ctx, org.ID, "Gone", "go")
	if err := s.DeleteProject(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}

	if p, _ := s.ProjectBySlug(ctx, org.ID, api.Slug); p.ReceivedEvents != 0 || p.FirstEventAt != nil || p.LastEventAt != nil {
		t.Fatalf("new project stats = %+v", p)
	}
	if err := s.EnqueueEvents(ctx, nil); err != nil {
		t.Fatalf("empty batch: %v", err)
	}

	t0 := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	event := func(projectID int64, n int, at time.Time) store.QueuedEvent {
		return store.QueuedEvent{
			ProjectID:  projectID,
			Kind:       store.KindSentryEvent,
			EventID:    fmt.Sprintf("%032x", n),
			Payload:    []byte(fmt.Sprintf(`{"n":%d,"bytes":"é\u0000"}`, n)),
			ReceivedAt: at,
		}
	}
	// More events than fit in one INSERT, from several projects, one of them deleted.
	var batch []store.QueuedEvent
	for i := range 250 {
		batch = append(batch, event(api.ID, i, t0.Add(time.Duration(i)*time.Millisecond)))
	}
	batch = append(batch, event(web.ID, 1000, t0.Add(time.Second)), event(gone.ID, 1001, t0))
	if err := s.EnqueueEvents(ctx, batch); err != nil {
		t.Fatal(err)
	}

	rows, err := d.Read.QueryContext(ctx, `SELECT project_id, kind, event_id, payload, received_at, available_at, attempts, claimed_by FROM ingest_queue ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	n := 0
	for rows.Next() {
		var (
			projectID, received, available int64
			attempts                       int
			kind, id                       string
			payload                        []byte
			claimedBy                      sql.NullString
		)
		if err := rows.Scan(&projectID, &kind, &id, &payload, &received, &available, &attempts, &claimedBy); err != nil {
			t.Fatal(err)
		}
		want := batch[n]
		if projectID != want.ProjectID || kind != store.KindSentryEvent || id != want.EventID || string(payload) != string(want.Payload) ||
			received != want.ReceivedAt.UnixMilli() || available != received || attempts != 0 || claimedBy.Valid {
			t.Fatalf("row %d = %d %s %s %q %d", n, projectID, kind, id, payload, received)
		}
		n++
	}
	if n != 251 {
		t.Fatalf("queued %d rows, want 251 (the deleted project's event dropped)", n)
	}

	p, _ := s.ProjectBySlug(ctx, org.ID, api.Slug)
	if p.ReceivedEvents != 250 || !p.FirstEventAt.Equal(t0) || !p.LastEventAt.Equal(t0.Add(249*time.Millisecond)) {
		t.Fatalf("api stats = %d, %v, %v", p.ReceivedEvents, p.FirstEventAt, p.LastEventAt)
	}

	// Later batches add to the count, keep the first time and only move the last time forward.
	if err := s.EnqueueEvents(ctx, []store.QueuedEvent{event(api.ID, 2000, t0.Add(-time.Hour))}); err != nil {
		t.Fatal(err)
	}
	p, _ = s.ProjectBySlug(ctx, org.ID, api.Slug)
	if p.ReceivedEvents != 251 || !p.FirstEventAt.Equal(t0) || !p.LastEventAt.Equal(t0.Add(249*time.Millisecond)) {
		t.Fatalf("api stats after an older event = %d, %v, %v", p.ReceivedEvents, p.FirstEventAt, p.LastEventAt)
	}
	if err := s.EnqueueEvents(ctx, []store.QueuedEvent{event(web.ID, 3000, t0.Add(time.Hour))}); err != nil {
		t.Fatal(err)
	}
	w, _ := s.ProjectBySlug(ctx, org.ID, web.Slug)
	if w.ReceivedEvents != 2 || !w.FirstEventAt.Equal(t0.Add(time.Second)) || !w.LastEventAt.Equal(t0.Add(time.Hour)) {
		t.Fatalf("web stats = %d, %v, %v", w.ReceivedEvents, w.FirstEventAt, w.LastEventAt)
	}

	// Deleting a project removes its queued events.
	if err := s.DeleteProject(ctx, web.ID); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := d.Read.QueryRowContext(ctx, d.Rebind(`SELECT count(*) FROM ingest_queue WHERE project_id = ?`), web.ID).Scan(&left); err != nil || left != 0 {
		t.Fatalf("queued events of a deleted project = %d, %v", left, err)
	}
}

// Several instances saving batches for the same projects at once must queue behind each other,
// not deadlock.
func TestEnqueueEventsConcurrently(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	owner := mustUser(t, s, "owner@example.com")
	org, _ := s.CreateOrganization(ctx, "Acme", owner.ID)
	a, _ := s.CreateProject(ctx, org.ID, "A", "go")
	b, _ := s.CreateProject(ctx, org.ID, "B", "go")

	const writers, batches = 4, 25
	errs := make(chan error, writers*batches)
	var wg sync.WaitGroup
	for w := range writers {
		wg.Go(func() {
			// Half the writers list the projects in the opposite order.
			first, second := a.ID, b.ID
			if w%2 == 1 {
				first, second = second, first
			}
			for i := range batches {
				errs <- s.EnqueueEvents(ctx, []store.QueuedEvent{
					{ProjectID: first, Kind: store.KindSentryEvent, EventID: fmt.Sprintf("%d-%d-1", w, i), Payload: []byte("{}"), ReceivedAt: time.Now()},
					{ProjectID: second, Kind: store.KindSentryEvent, EventID: fmt.Sprintf("%d-%d-2", w, i), Payload: []byte("{}"), ReceivedAt: time.Now()},
				})
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []store.Project{a, b} {
		got, err := s.ProjectBySlug(ctx, org.ID, p.Slug)
		if err != nil {
			t.Fatal(err)
		}
		if got.ReceivedEvents != writers*batches {
			t.Errorf("%s received_events = %d, want %d", p.Name, got.ReceivedEvents, writers*batches)
		}
	}
}

func TestEnqueueEventsOnlyDeletedProjects(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	owner := mustUser(t, s, "owner@example.com")
	org, _ := s.CreateOrganization(ctx, "Acme", owner.ID)
	p, _ := s.CreateProject(ctx, org.ID, "API", "go")
	if err := s.DeleteProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	err := s.EnqueueEvents(ctx, []store.QueuedEvent{{ProjectID: p.ID, Kind: store.KindSentryEvent, EventID: "x", Payload: []byte("{}"), ReceivedAt: time.Now()}})
	if err != nil {
		t.Fatalf("events of a deleted project must be dropped quietly: %v", err)
	}
}
