package main

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/auth"
	"github.com/tracelet-sh/tracelet/internal/db"
	"github.com/tracelet-sh/tracelet/internal/db/dbtest"
	"github.com/tracelet-sh/tracelet/internal/store"
)

func sqliteEnv(t *testing.T) (func(string) string, string) {
	t.Helper()
	url := "sqlite://" + filepath.Join(t.TempDir(), "a.db")
	return func(k string) string {
		if k == "TRACELET_DATABASE_URL" {
			return url
		}
		return ""
	}, url
}

func openTestStore(t *testing.T, url string) *store.Store {
	t.Helper()
	d, err := db.Open(t.Context(), dbtest.Config(url))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return store.New(d)
}

func runCmd(t *testing.T, env func(string) string, stdin string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := run(context.Background(), args, strings.NewReader(stdin), &out, io.Discard, env)
	return out.String(), err
}

func TestCreateAdminBeforeSetupCreatesDefaultOrganization(t *testing.T) {
	env, url := sqliteEnv(t)

	out, err := runCmd(t, env, "password123\n", "createadmin", "--email", "Root@Example.com", "--name", "Root")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `created admin root@example.com and organization "Default"`) {
		t.Fatalf("output = %q", out)
	}

	st := openTestStore(t, url)
	u, err := st.UserByEmail(t.Context(), "root@example.com")
	if err != nil || !u.IsSuperuser {
		t.Fatalf("user = %+v, %v", u, err)
	}
	if ok, _ := auth.VerifyPassword("password123", u.PasswordHash); !ok {
		t.Fatal("password not set from stdin")
	}
	if needs, _ := st.NeedsSetup(t.Context()); needs {
		t.Fatal("createadmin did not complete setup")
	}
}

func TestCreateAdminAfterSetup(t *testing.T) {
	env, _ := sqliteEnv(t)
	if _, err := runCmd(t, env, "password123", "createadmin", "--email", "a@example.com", "--name", "A"); err != nil {
		t.Fatal(err)
	}

	out, err := runCmd(t, env, "password123", "createadmin", "--email", "b@example.com", "--name", "B")
	if err != nil || strings.TrimSpace(out) != "created admin b@example.com" {
		t.Fatalf("second admin = %q, %v", out, err)
	}
	if _, err := runCmd(t, env, "password123", "createadmin", "--email", "a@example.com", "--name", "A"); err == nil || !strings.Contains(err.Error(), "resetpassword") {
		t.Fatalf("duplicate admin err = %v", err)
	}
}

func TestCreateAdminValidatesInput(t *testing.T) {
	env, _ := sqliteEnv(t)
	for name, tc := range map[string]struct {
		stdin string
		args  []string
		want  string
	}{
		"bad email":      {"password123", []string{"--email", "nope", "--name", "A"}, "--email"},
		"missing name":   {"password123", []string{"--email", "a@example.com"}, "--name"},
		"short password": {"short", []string{"--email", "a@example.com", "--name", "A"}, "at least 8"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := runCmd(t, env, tc.stdin, append([]string{"createadmin"}, tc.args...)...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want mention of %q", err, tc.want)
			}
		})
	}
}

func TestResetPassword(t *testing.T) {
	env, url := sqliteEnv(t)
	if _, err := runCmd(t, env, "password123", "createadmin", "--email", "a@example.com", "--name", "A"); err != nil {
		t.Fatal(err)
	}

	st := openTestStore(t, url)
	u, _ := st.UserByEmail(t.Context(), "a@example.com")
	now := u.CreatedAt
	if err := st.CreateSession(t.Context(), store.Session{ID: "s", UserID: u.ID, CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	out, err := runCmd(t, env, "new-password\n", "resetpassword", "A@example.com")
	if err != nil || !strings.Contains(out, "password updated for a@example.com") {
		t.Fatalf("reset = %q, %v", out, err)
	}
	u, _ = st.UserByEmail(t.Context(), "a@example.com")
	if ok, _ := auth.VerifyPassword("new-password", u.PasswordHash); !ok {
		t.Fatal("password not changed")
	}
	if _, _, err := st.SessionUser(t.Context(), "s"); err == nil {
		t.Fatal("session survived reset")
	}

	if _, err := runCmd(t, env, "new-password", "resetpassword", "ghost@example.com"); err == nil || !strings.Contains(err.Error(), "no user") {
		t.Fatalf("unknown user err = %v", err)
	}
	if _, err := runCmd(t, env, "", "resetpassword"); err == nil {
		t.Fatal("missing email accepted")
	}
}
