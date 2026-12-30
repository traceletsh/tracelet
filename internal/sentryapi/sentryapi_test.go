package sentryapi

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/artifact"
	"github.com/traceletsh/tracelet/internal/auth"
	"github.com/traceletsh/tracelet/internal/blob"
	"github.com/traceletsh/tracelet/internal/db/dbtest"
	"github.com/traceletsh/tracelet/internal/store"
)

type cli struct {
	t     *testing.T
	srv   *httptest.Server
	store *store.Store
	org   store.Organization
	owner int64
	token string

	mu  sync.Mutex
	now time.Time
}

func (c *cli) clock() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *cli) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// newCLI serves the API with an organization "default", a project "web" and a CI token for it,
// as sentry-cli finds them.
func newCLI(t *testing.T) *cli {
	t.Helper()
	d := dbtest.Open(t)
	st := store.New(d)
	c := &cli{t: t, store: st, now: time.Now()}
	st.SetClock(c.clock)
	public := &url.URL{Scheme: "http", Host: "tracelet.test"}
	logger := slog.New(slog.DiscardHandler)
	a := New(Options{
		Store: st, PublicURL: public, Logger: logger, MaxBundleSize: 1 << 20,
		Artifacts: &artifact.Service{Store: st, Blobs: blob.NewDatabase(d), Logger: logger, MaxBundleSize: 1 << 20},
	})
	a.now = c.clock

	ctx := t.Context()
	u, org, err := st.Setup(ctx, store.NewUser{Email: "owner@acme.test", Name: "Owner", PasswordHash: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateProject(ctx, org.ID, "Web", "javascript"); err != nil {
		t.Fatal(err)
	}
	c.org, c.owner = org, u.ID
	c.token = c.newToken(u.ID, nil)

	mux := http.NewServeMux()
	a.Register(mux)
	c.srv = httptest.NewServer(mux)
	t.Cleanup(c.srv.Close)
	return c
}

func (c *cli) newToken(userID int64, expires *time.Time) string {
	c.t.Helper()
	token, hash := auth.NewOrgToken("http://tracelet.test", c.org.Slug, c.clock())
	_, err := c.store.CreateAPIToken(c.t.Context(), c.org.ID, store.NewAPIToken{
		Name: "CI", Hash: hash, LastCharacters: token[len(token)-4:], Scopes: []string{store.ScopeCI},
		CreatedBy: userID, ExpiresAt: expires,
	})
	if err != nil {
		c.t.Fatal(err)
	}
	return token
}
