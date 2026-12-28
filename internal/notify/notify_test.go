package notify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/config"
	"github.com/tracelet-sh/tracelet/internal/store"
)

func TestCheckURL(t *testing.T) {
	cases := []struct {
		kind store.ChannelKind
		url  string
		ok   bool
	}{
		{store.ChannelSlack, "https://hooks.slack.com/services/T0/B0/xyz", true},
		{store.ChannelSlack, "https://HOOKS.SLACK.COM/services/T0/B0/xyz", true},
		{store.ChannelSlack, "http://hooks.slack.com/services/T0/B0/xyz", false},
		{store.ChannelSlack, "https://hooks.slack.com.evil.test/services/x", false},
		{store.ChannelSlack, "https://example.com/services/x", false},
		{store.ChannelSlack, "https://hooks.slack.com/other", false},
		{store.ChannelWebhook, "https://example.com/hook", true},
		{store.ChannelWebhook, "http://10.0.0.5:8000/hook", true},
		{store.ChannelWebhook, "ftp://example.com/hook", false},
		{store.ChannelWebhook, "example.com/hook", false},
		{store.ChannelWebhook, "https://example.com/" + strings.Repeat("a", maxURLLength), false},
		{"email", "https://example.com", false},
	}
	for _, c := range cases {
		if err := CheckURL(c.kind, c.url); (err == nil) != c.ok {
			t.Errorf("CheckURL(%s, %q) = %v, want ok %v", c.kind, c.url, err, c.ok)
		}
	}
}

// signed is the HMAC computed independently with openssl.
const signed = "6d204545ff126a339c00513d93603299c984074ce1331c3537c3f6c976b49019"

func TestSign(t *testing.T) {
	at := time.Unix(1767225600, 0)
	got := Sign("whsec_test", at, []byte(`{"a":1}`))
	// printf '1767225600.{"a":1}' | openssl dgst -sha256 -hmac whsec_test
	if want := "t=1767225600,v1=" + signed; got != want {
		t.Fatalf("Sign = %q, want %q", got, want)
	}
	if Sign("whsec_test", at, []byte(`{"a":2}`)) == got || Sign("other", at, []byte(`{"a":1}`)) == got {
		t.Fatal("the signature does not depend on the body and secret")
	}
}

var (
	testOrg     = "acme"
	testProject = store.Project{ID: 7, OrganizationID: 1, Slug: "shop", Name: "Shop", Platform: "python"}
	testIssue   = store.Issue{
		ID: 42, ProjectID: 7, Number: 3, Title: "ZeroDivisionError: division by zero", Culprit: "cart.total",
		Level: "error", Priority: store.PriorityHigh, Status: store.IssueUnresolved, TimesSeen: 12, UsersSeen: 1,
		LastRelease: "shop@1.5.0",
		FirstSeenAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), LastSeenAt: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC),
	}
)

// fakeStore records what the sender did with each delivery.
type fakeStore struct {
	mu       sync.Mutex
	pending  []store.Delivery
	finished map[int64]store.DeliveryStatus
	reasons  map[int64]string
	retries  map[int64]time.Time
}

func (f *fakeStore) ClaimDeliveries(context.Context, string, int, time.Duration) ([]store.Delivery, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.pending
	f.pending = nil
	return out, nil
}

func (f *fakeStore) FinishDelivery(_ context.Context, id int64, status store.DeliveryStatus, reason string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finished[id], f.reasons[id] = status, reason
	return nil
}

func (f *fakeStore) RetryDelivery(_ context.Context, id int64, at time.Time, reason string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.retries[id], f.reasons[id] = at, reason
	return nil
}

func newTestSender(t *testing.T, deliveries ...store.Delivery) (*Sender, *fakeStore) {
	t.Helper()
	fs := &fakeStore{pending: deliveries, finished: map[int64]store.DeliveryStatus{}, reasons: map[int64]string{}, retries: map[int64]time.Time{}}
	s := New(Options{
		Store:     fs,
		Config:    config.Alerts{BatchSize: 10, Lease: time.Minute, Timeout: 2 * time.Second, MaxAttempts: 3, RetryDelay: 10 * time.Second, AllowPrivateNetworks: true},
		PublicURL: &url.URL{Scheme: "https", Host: "tracelet.example.com"},
		Logger:    slog.New(slog.DiscardHandler),
	})
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	return s, fs
}

func delivery(id int64, ch store.AlertChannel, reason store.AlertReason, attempts int) store.Delivery {
	return store.Delivery{ID: id, Reason: reason, Attempts: attempts, Channel: ch, Issue: testIssue, Project: testProject, OrgSlug: testOrg, OrgName: "Acme"}
}

func TestWebhook(t *testing.T) {
	var (
		got    webhookBody
		header http.Header
		raw    []byte
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header = r.Header
		raw, _ = io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
	}))
	defer srv.Close()
	ch := store.AlertChannel{ID: 1, Kind: store.ChannelWebhook, URL: srv.URL + "/hook", Secret: "whsec_abc"}
	s, fs := newTestSender(t, delivery(5, ch, store.AlertNewIssue, 1))

	if n, err := s.RunOnce(t.Context()); n != 1 || err != nil {
		t.Fatalf("RunOnce = %d, %v", n, err)
	}
	if fs.finished[5] != store.DeliverySent {
		t.Fatalf("status = %q", fs.finished[5])
	}
	if got.Type != "issue.created" || got.Issue == nil || got.Issue.ShortID != "SHOP-3" || got.Issue.Events != 12 ||
		got.Project.Slug != "shop" || got.Organization.Slug != "acme" || got.URL != "https://tracelet.example.com/o/acme/issues/42" {
		t.Fatalf("body = %s", raw)
	}
	if header.Get("Tracelet-Delivery") != "5" || header.Get("Content-Type") != "application/json" ||
		!strings.HasPrefix(header.Get("User-Agent"), "Tracelet/") {
		t.Fatalf("headers = %v", header)
	}
	if want := Sign("whsec_abc", s.now(), raw); header.Get("Tracelet-Signature") != want {
		t.Fatalf("signature = %q, want %q", header.Get("Tracelet-Signature"), want)
	}
}

func TestSlack(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		if r.Header.Get("Tracelet-Signature") != "" {
			t.Error("a Slack request was signed")
		}
	}))
	defer srv.Close()
	ch := store.AlertChannel{ID: 1, Kind: store.ChannelSlack, URL: srv.URL}
	issue := testIssue
	issue.Title = "Error: <script> & <@here>"
	d := delivery(1, ch, store.AlertRegression, 1)
	d.Issue = issue
	s, _ := newTestSender(t, d)
	if _, err := s.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	text := string(b)
	for _, want := range []string{
		`"text":"Regression in Shop: Error: \u0026lt;script\u0026gt; \u0026amp; \u0026lt;@here\u0026gt;"`,
		`|Error: \u0026lt;script\u0026gt; \u0026amp; \u0026lt;@here\u0026gt;\u003e*`,
		`https://tracelet.example.com/o/acme/issues/42|`,
		`SHOP-3 · 12 events · 1 user · release shop@1.5.0`,
		"`cart.total`",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("message lacks %s:\n%s", want, text)
		}
	}
}

func TestFailures(t *testing.T) {
	status := map[string]int{"/gone": http.StatusNotFound, "/busy": http.StatusServiceUnavailable, "/slow": http.StatusTooManyRequests, "/moved": http.StatusFound}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/moved" {
			w.Header().Set("Location", "http://169.254.169.254/")
		}
		w.WriteHeader(status[r.URL.Path])
		_, _ = w.Write([]byte("no_service"))
	}))
	defer srv.Close()
	hook := func(path string) store.AlertChannel {
		return store.AlertChannel{ID: 1, Kind: store.ChannelSlack, URL: srv.URL + path}
	}
	s, fs := newTestSender(t,
		delivery(1, hook("/gone"), store.AlertNewIssue, 1),
		delivery(2, hook("/busy"), store.AlertNewIssue, 2),
		delivery(3, hook("/busy"), store.AlertNewIssue, 3),
		delivery(4, hook("/slow"), store.AlertNewIssue, 1),
		delivery(5, hook("/moved"), store.AlertNewIssue, 1),
	)
	if _, err := s.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if fs.finished[1] != store.DeliveryFailed || fs.reasons[1] != "the channel answered 404 Not Found: no_service" {
		t.Errorf("404: %q %q", fs.finished[1], fs.reasons[1])
	}
	if at := fs.retries[2]; !at.Equal(s.now().Add(20 * time.Second)) {
		t.Errorf("second attempt retries at %v", at)
	}
	if fs.finished[3] != store.DeliveryFailed {
		t.Errorf("last attempt = %q", fs.finished[3])
	}
	if _, ok := fs.retries[4]; !ok {
		t.Errorf("429 was not retried")
	}
	if fs.finished[5] != store.DeliveryFailed || !strings.Contains(fs.reasons[5], "redirects are not followed") {
		t.Errorf("redirect: %q %q", fs.finished[5], fs.reasons[5])
	}
}

func TestTransportErrorHidesURL(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL + "/services/T0/B0/secret-token"
	srv.Close()
	s, _ := newTestSender(t)
	err := s.Test(t.Context(), store.AlertChannel{Kind: store.ChannelSlack, URL: url}, "acme", "Acme")
	if err == nil || strings.Contains(err.Error(), "secret-token") || !strings.HasPrefix(err.Error(), "could not reach the channel") {
		t.Fatalf("error = %v", err)
	}
}

func TestPrivateNetworks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	ch := store.AlertChannel{ID: 1, Kind: store.ChannelWebhook, URL: srv.URL, Secret: "s"}

	s, _ := newTestSender(t)
	if err := s.Test(t.Context(), ch, "acme", "Acme"); err != nil {
		t.Fatalf("allowed: %v", err)
	}
	s.client = newClient(time.Second, false)
	err := s.Test(t.Context(), ch, "acme", "Acme")
	if !errors.Is(err, errBlockedAddress) || !isPermanent(err) {
		t.Fatalf("blocked: %v", err)
	}

	for addr, public := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true, "127.0.0.1": false, "10.1.2.3": false, "192.168.0.1": false,
		"172.16.0.1": false, "169.254.169.254": false, "100.64.0.1": false, "0.0.0.0": false, "::1": false,
		"fd00::1": false, "fe80::1": false, "::ffff:127.0.0.1": false, "224.0.0.1": false,
	} {
		if got := isPublic(netip.MustParseAddr(addr)); got != public {
			t.Errorf("isPublic(%s) = %v", addr, got)
		}
	}
}

func TestTestAlert(t *testing.T) {
	var (
		got webhookBody
		ids []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		ids = append(ids, r.Header.Get(DeliveryHeader))
	}))
	defer srv.Close()
	s, _ := newTestSender(t)
	if err := s.Test(t.Context(), store.AlertChannel{Kind: store.ChannelWebhook, URL: srv.URL, Secret: "s"}, "acme", "Acme"); err != nil {
		t.Fatal(err)
	}
	if err := s.Test(t.Context(), store.AlertChannel{Kind: store.ChannelWebhook, URL: srv.URL, Secret: "s"}, "acme", "Acme"); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || !strings.HasPrefix(ids[0], "test-") || len(ids[0]) < 20 || ids[0] == ids[1] {
		t.Fatalf("test delivery ids = %q", ids)
	}
	if got.Type != "test" || got.Issue != nil || got.Project != nil || got.URL != "https://tracelet.example.com/o/acme/settings/alerts" {
		t.Fatalf("test body = %+v", got)
	}
}
