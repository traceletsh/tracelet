package uptime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testCheck(url string) Check {
	c := New(1, url, time.Now())
	c.Timeout = 2 * time.Second
	return c
}

func TestCheckerJudgesResponses(t *testing.T) {
	var headers http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers = r.Header.Clone()
		switch r.URL.Path {
		case "/down":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/moved":
			http.Redirect(w, r, "/", http.StatusFound)
		case "/slow":
			time.Sleep(300 * time.Millisecond)
		default:
			_, _ = w.Write([]byte("status: all good"))
		}
	}))
	defer srv.Close()
	checker := NewChecker(true)

	c := testCheck(srv.URL + "/moved")
	c.BodyContains = "all good"
	c.TraceRequests = true
	res := checker.Run(t.Context(), c)
	if !res.OK || res.StatusCode != http.StatusOK || res.Reason != "" || res.Duration <= 0 {
		t.Fatalf("up = %+v", res)
	}
	if !strings.HasPrefix(headers.Get("User-Agent"), "Tracelet-Uptime/") {
		t.Errorf("user agent %q", headers.Get("User-Agent"))
	}
	if len(res.TraceID) != 32 || !strings.Contains(headers.Get("traceparent"), res.TraceID) ||
		!strings.HasPrefix(headers.Get("sentry-trace"), res.TraceID+"-") {
		t.Errorf("trace %q, headers %v", res.TraceID, headers)
	}

	c.BodyContains = "maintenance"
	if res := checker.Run(t.Context(), c); res.OK || res.Reason != ReasonContent || !strings.Contains(res.Detail, "maintenance") {
		t.Errorf("content = %+v", res)
	}

	res = checker.Run(t.Context(), testCheck(srv.URL+"/down"))
	if res.OK || res.Reason != ReasonStatus || res.StatusCode != http.StatusServiceUnavailable || res.Detail != "Responded 503; expected 200-299." {
		t.Errorf("status = %+v", res)
	}
	c = testCheck(srv.URL + "/down")
	c.Statuses = Statuses{{200, 299}, {503, 503}}
	if res := checker.Run(t.Context(), c); !res.OK {
		t.Errorf("expected 503 = %+v", res)
	}

	c = testCheck(srv.URL + "/slow")
	c.Timeout = 50 * time.Millisecond
	if res := checker.Run(t.Context(), c); res.OK || res.Reason != ReasonTimeout {
		t.Errorf("timeout = %+v", res)
	}
}

func TestCheckerFailures(t *testing.T) {
	checker := NewChecker(true)
	if res := checker.Run(t.Context(), testCheck("http://tracelet-uptime-test.invalid/")); res.Reason != ReasonDNS {
		t.Errorf("dns = %+v", res)
	}

	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer tlsSrv.Close()
	if res := checker.Run(t.Context(), testCheck(tlsSrv.URL)); res.Reason != ReasonTLS || !strings.Contains(res.Detail, "trusted") {
		t.Errorf("tls = %+v", res)
	}

	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	addr := closed.URL
	closed.Close()
	if res := checker.Run(t.Context(), testCheck(addr)); res.Reason != ReasonConnection {
		t.Errorf("connection = %+v", res)
	}

	loops := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/again", http.StatusFound)
	}))
	defer loops.Close()
	if res := checker.Run(t.Context(), testCheck(loops.URL)); res.Reason != ReasonConnection || !strings.Contains(res.Detail, "Redirected") {
		t.Errorf("redirects = %+v", res)
	}
}

func TestCheckerBlocksPrivateAddresses(t *testing.T) {
	local := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer local.Close()
	res := NewChecker(false).Run(context.Background(), testCheck(local.URL))
	if res.OK || res.Reason != ReasonBlocked {
		t.Fatalf("private = %+v", res)
	}
}

func TestParseStatuses(t *testing.T) {
	s, err := ParseStatuses(" 200-299, 301 ,404")
	if err != nil || s.String() != "200-299, 301, 404" || !s.Match(301) || s.Match(302) || !s.Match(250) {
		t.Fatalf("statuses = %v, %v", s, err)
	}
	for _, bad := range []string{"", "ok", "99", "600", "300-200", "200-"} {
		if _, err := ParseStatuses(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestParseURL(t *testing.T) {
	if u, err := ParseURL(" https://example.com/health#top ", false); err != nil || u != "https://example.com/health" {
		t.Errorf("url = %q, %v", u, err)
	}
	for _, bad := range []string{"", "example.com", "ftp://example.com", "https://user:pw@example.com",
		"http://localhost:8080", "http://127.0.0.1/", "http://[::1]/", "http://10.0.0.5/", "http://app.localhost/"} {
		if _, err := ParseURL(bad, false); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if _, err := ParseURL("http://localhost:8080", true); err != nil {
		t.Errorf("private allowed: %v", err)
	}
}

func TestEvent(t *testing.T) {
	c := testCheck("https://shop.example.com/api/health?deep=1")
	c.ID, c.Name = 7, "Shop API"
	e := c.Event("abc", Result{At: time.Now(), StatusCode: 502, Reason: ReasonStatus, Detail: "Responded 502."})
	if e.Message != "Shop API is down" || e.Transaction != "shop.example.com/api/health" || e.Tags["http.status_code"] != "502" ||
		e.Tags["uptime.failure"] != "status" || e.Environment != "production" || e.Request.URL != c.URL {
		t.Errorf("event = %+v", e)
	}
	other := c.Event("def", Result{At: time.Now(), Reason: ReasonTimeout})
	if len(e.Fingerprint) == 0 || e.Fingerprint[1] != other.Fingerprint[1] {
		t.Errorf("fingerprints %v and %v", e.Fingerprint, other.Fingerprint)
	}
}
