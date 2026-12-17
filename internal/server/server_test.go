package server

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/config"
)

func testHTTPConfig(port int) config.HTTP {
	return config.HTTP{
		Host:              "127.0.0.1",
		Port:              port,
		ReadHeaderTimeout: time.Second,
		IdleTimeout:       time.Second,
		ShutdownTimeout:   5 * time.Second,
	}
}

func TestHealthz(t *testing.T) {
	s := New(testHTTPConfig(0), slog.New(slog.DiscardHandler), nil, nil)

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := rec.Body.String(); got != `{"status":"ok"}` {
		t.Fatalf("body = %q", got)
	}
	if rec.Header().Get(RequestIDHeader) == "" {
		t.Fatal("middleware chain not applied: missing request id")
	}
}

func TestUIIsFallbackRoute(t *testing.T) {
	ui := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ui"))
	})
	h := New(testHTTPConfig(0), slog.New(slog.DiscardHandler), nil, ui).Handler()

	for target, want := range map[string]string{"/": "ui", "/issues": "ui", "/healthz": `{"status":"ok"}`} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Body.String() != want {
			t.Errorf("GET %s = %q, want %q", target, rec.Body.String(), want)
		}
	}
}

func TestAPIIsMountedUnderAPIPrefix(t *testing.T) {
	api := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("api"))
	})
	ui := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ui"))
	})
	h := New(testHTTPConfig(0), slog.New(slog.DiscardHandler), api, ui).Handler()

	for target, want := range map[string]string{"/api/v1/me": "api", "/api/nope": "api", "/apix": "ui"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Body.String() != want {
			t.Errorf("GET %s = %q, want %q", target, rec.Body.String(), want)
		}
	}
}

func TestUIRejectsWrites(t *testing.T) {
	ui := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ui"))
	})
	h := New(testHTTPConfig(0), slog.New(slog.DiscardHandler), nil, ui).Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/issues", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

func TestNoUIWhenDisabled(t *testing.T) {
	h := New(testHTTPConfig(0), slog.New(slog.DiscardHandler), nil, nil).Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestServeShutsDownOnCancel(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := New(testHTTPConfig(ln.Addr().(*net.TCPAddr).Port), slog.New(slog.DiscardHandler), nil, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, ln) }()

	resp, err := http.Get("http://" + ln.Addr().String() + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}
}
