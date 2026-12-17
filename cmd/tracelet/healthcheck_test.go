package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func envForServer(t *testing.T, srv *httptest.Server) func(string) string {
	t.Helper()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	return func(k string) string {
		if k == "TRACELET_HTTP_PORT" {
			return strconv.Itoa(port)
		}
		return ""
	}
}

func TestHealthcheckOK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	if err := run(context.Background(), []string{"healthcheck"}, nil, nil, nil, envForServer(t, srv)); err != nil {
		t.Fatalf("healthcheck: %v", err)
	}
}

func TestHealthcheckUnhealthy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	err := run(context.Background(), []string{"healthcheck"}, nil, nil, nil, envForServer(t, srv))
	if err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("err = %v, want 503", err)
	}
}

func TestLoopbackFor(t *testing.T) {
	for in, want := range map[string]string{"": "127.0.0.1", "0.0.0.0": "127.0.0.1", "::": "::1", "10.0.0.5": "10.0.0.5"} {
		if got := loopbackFor(in); got != want {
			t.Errorf("loopbackFor(%q) = %q, want %q", in, got, want)
		}
	}
}
