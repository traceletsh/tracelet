package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
	"github.com/tracelet-sh/tracelet/internal/db/dbtest"
	"github.com/tracelet-sh/tracelet/internal/store"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().(*net.TCPAddr).Port
}

// TestServeIngest runs the real server: an SDK request from another origin is accepted without a
// session, its event is in the queue, and the server then shuts down cleanly.
func TestServeIngest(t *testing.T) {
	dbURL := dbtest.URL(t)
	port := freePort(t)
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	env := map[string]string{
		"TRACELET_DATABASE_URL":        dbURL,
		"TRACELET_HTTP_HOST":           "127.0.0.1",
		"TRACELET_HTTP_PORT":           strconv.Itoa(port),
		"TRACELET_WEB_ENABLED":         "false",
		"TRACELET_INGEST_BATCH_WINDOW": "50ms",
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"serve"}, nil, &bytes.Buffer{}, &bytes.Buffer{}, func(k string) string { return env[k] })
	}()

	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := http.Get(base + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not start: %v", err)
		}
		select {
		case err := <-done:
			t.Fatalf("server stopped: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
	}

	d, err := db.Open(t.Context(), dbtest.Config(dbURL))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	st := store.New(d)
	u, err := st.CreateUser(t.Context(), store.NewUser{Email: "owner@example.com", Name: "Owner", PasswordHash: "x"})
	if err != nil {
		t.Fatal(err)
	}
	org, err := st.CreateOrganization(t.Context(), "Acme", u.ID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.CreateProject(t.Context(), org.ID, "Shop", "javascript")
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := st.ProjectKeys(t.Context(), p.ID)

	body := `{"event_id":"fc6d8c0c43fc4630ad850ee518f1b9d0"}` + "\n" + `{"type":"event"}` + "\n" + `{"message":"hi"}` + "\n"
	url := base + "/api/" + strconv.FormatInt(p.ID, 10) + "/envelope/?sentry_key=" + keys[0].PublicKey + "&sentry_version=7"
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	// What a browser SDK on another site sends; the UI's API would reject this as CSRF.
	req.Header.Set("Content-Type", "text/plain;charset=UTF-8")
	req.Header.Set("Origin", "https://shop.example.com")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("status = %d, headers %v", resp.StatusCode, resp.Header)
	}

	// The running server's workers turn the queued event into an issue.
	var issues []store.Issue
	for deadline := time.Now().Add(10 * time.Second); len(issues) == 0 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
		if issues, err = st.Issues(t.Context(), p.ID); err != nil {
			t.Fatal(err)
		}
	}
	if len(issues) != 1 || issues[0].Title != "hi" || issues[0].TimesSeen != 1 {
		t.Fatalf("issues = %+v", issues)
	}

	stop()
	if err := <-done; err != nil {
		t.Fatalf("serve: %v", err)
	}
	var n int
	if err := d.Read.QueryRowContext(t.Context(), `SELECT count(*) FROM ingest_queue`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("queued events left = %d, %v", n, err)
	}
}
