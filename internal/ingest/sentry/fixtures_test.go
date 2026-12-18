package sentry

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixture is a request recorded from an official SDK by scripts/capture-fixtures.
type fixture struct {
	Name    string
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Query   string            `json:"query"`
	Headers map[string]string `json:"headers"`
	Body    []byte
}

const (
	fixtureKey     = "0123456789abcdef0123456789abcdef"
	fixtureProject = 42
)

func loadFixtures(t testing.TB) []fixture {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "testdata", "sentry")
	metas, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(metas) == 0 {
		t.Fatalf("no fixtures in %s", dir)
	}
	out := make([]fixture, 0, len(metas))
	for _, meta := range metas {
		raw, err := os.ReadFile(meta)
		if err != nil {
			t.Fatal(err)
		}
		f := fixture{Name: strings.TrimSuffix(filepath.Base(meta), ".json")}
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatalf("%s: %v", meta, err)
		}
		if f.Body, err = os.ReadFile(strings.TrimSuffix(meta, ".json") + ".body"); err != nil {
			t.Fatal(err)
		}
		out = append(out, f)
	}
	return out
}

// decoded returns the fixture body as the SDK wrote it, before compression.
func (f fixture) decoded(t testing.TB) []byte {
	t.Helper()
	if f.Headers["Content-Encoding"] != "gzip" {
		return f.Body
	}
	zr, err := gzip.NewReader(bytes.NewReader(f.Body))
	if err != nil {
		t.Fatalf("%s: %v", f.Name, err)
	}
	b, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("%s: %v", f.Name, err)
	}
	return b
}

func (f fixture) isEnvelope() bool { return strings.Contains(f.Path, "/envelope/") }
