// Package sentrytest loads the requests recorded from official Sentry SDKs in testdata/sentry.
package sentrytest

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const (
	// Key is the client key every fixture carries, in headers, query strings and DSNs.
	Key = "0123456789abcdef0123456789abcdef"
	// Project is the project id in every fixture's path.
	Project = 42
)

// Fixture is a request recorded from an official SDK by scripts/capture-fixtures.
type Fixture struct {
	Name    string
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Query   string            `json:"query"`
	Headers map[string]string `json:"headers"`
	Body    []byte
}

func Load(t testing.TB) []Fixture {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "testdata", "sentry")
	fsys := os.DirFS(dir)
	metas, err := fs.Glob(fsys, "*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(metas) == 0 {
		t.Fatalf("no fixtures in %s", dir)
	}
	out := make([]Fixture, 0, len(metas))
	for _, meta := range metas {
		raw, err := fs.ReadFile(fsys, meta)
		if err != nil {
			t.Fatal(err)
		}
		f := Fixture{Name: strings.TrimSuffix(meta, ".json")}
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatalf("%s: %v", meta, err)
		}
		if f.Body, err = fs.ReadFile(fsys, f.Name+".body"); err != nil {
			t.Fatal(err)
		}
		out = append(out, f)
	}
	return out
}

// Decoded returns the fixture body as the SDK wrote it, before compression.
func (f Fixture) Decoded(t testing.TB) []byte {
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

func (f Fixture) IsEnvelope() bool { return strings.Contains(f.Path, "/envelope/") }
