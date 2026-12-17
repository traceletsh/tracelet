package dsn

import (
	"net/url"
	"testing"
)

func TestBuild(t *testing.T) {
	for ingest, want := range map[string]string{
		"https://ingest.tracelet.sh":       "https://abc123@ingest.tracelet.sh/42",
		"http://localhost:8080":            "http://abc123@localhost:8080/42",
		"https://example.com/tracelet":     "https://abc123@example.com/tracelet/42",
		"https://example.com/tracelet/":    "https://abc123@example.com/tracelet/42",
		"http://[::1]:8080":                "http://abc123@[::1]:8080/42",
		"https://errors.example.com:8443/": "https://abc123@errors.example.com:8443/42",
	} {
		u, err := url.Parse(ingest)
		if err != nil {
			t.Fatal(err)
		}
		if got := Build(u, "abc123", 42); got != want {
			t.Errorf("Build(%s) = %s, want %s", ingest, got, want)
		}
	}
}
