package sourcemap

import (
	"archive/zip"
	"io"
	"strings"
	"testing"
)

// bundleFile reads a file of a bundle the upload tests use: a small app built with esbuild
// or Vite, uploaded by a real sentry-cli or bundler plugin.
func bundleFile(t *testing.T, bundle, name string) []byte {
	t.Helper()
	zr, err := zip.OpenReader("../artifact/testdata/" + bundle)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	for _, f := range zr.File {
		if f.Name == name {
			r, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = r.Close() }()
			b, err := io.ReadAll(r)
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
	}
	t.Fatalf("%s has no %s", bundle, name)
	return nil
}

// TestLookup checks positions of a real stack against what the source-map-js library gives
// for them.
func TestLookup(t *testing.T) {
	m, err := Parse(bundleFile(t, "sentry-cli-4.zip", "_/_/assets/app.js.map"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		line, col int
		want      Token
	}{
		{2, 69, Token{Source: "../../src/util.js", Line: 4, Column: 10}},
		{2, 172, Token{Source: "../../src/main.js", Line: 4, Column: 34, Name: "parsePrice"}},
		{2, 165, Token{Source: "../../src/main.js", Line: 4, Column: 20}},
		{2, 246, Token{Source: "../../src/main.js", Line: 8, Column: 2, Name: "checkout"}},
		{2, 294, Token{Source: "../../src/main.js", Line: 9, Column: 1}},
	} {
		// Stacks count from 1, maps from 0.
		got, ok := m.Lookup(c.line-1, c.col-1)
		if !ok || got.Source != c.want.Source || got.Line+1 != c.want.Line || got.Column != c.want.Column || got.Name != c.want.Name {
			t.Errorf("%d:%d = %+v, %v; want %+v", c.line, c.col, got, ok, c.want)
		}
	}
	for _, pos := range [][2]int{{0, 0}, {1, 0}, {5, 0}, {-1, 3}} {
		if got, ok := m.Lookup(pos[0], pos[1]); ok {
			t.Errorf("%v has a mapping: %+v", pos, got)
		}
	}
	tok, _ := m.Lookup(1, 68)
	if lines := tok.SourceLines(); len(lines) < 4 || !strings.Contains(lines[3], "throw new TypeError") {
		t.Errorf("source = %q", lines)
	}
}

func TestParseSections(t *testing.T) {
	m, err := Parse([]byte(`{"version":3,"sections":[
		{"offset":{"line":0,"column":0},"map":{"version":3,"sources":["a.js"],"names":["one"],"mappings":"AAAAA"}},
		{"offset":{"line":1,"column":10},"map":{"version":3,"sourceRoot":"src","sources":["b.js"],"names":[],"mappings":"AACA,EAAE"}}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	if tok, ok := m.Lookup(0, 5); !ok || tok.Source != "a.js" || tok.Name != "one" {
		t.Errorf("first section = %+v, %v", tok, ok)
	}
	if tok, ok := m.Lookup(1, 12); !ok || tok.Source != "src/b.js" || tok.Line != 1 || tok.Column != 2 {
		t.Errorf("second section = %+v, %v", tok, ok)
	}
	if tok, ok := m.Lookup(1, 5); ok {
		t.Errorf("before the second section starts, past the first one's lines = %+v", tok)
	}
}

func TestParseNegativeDeltas(t *testing.T) {
	// "IAEA" is column 4 at source line +2; on the next line "AAFA" is column 0 at source
	// line -2 from there, as F encodes -2.
	m, err := Parse([]byte(`{"version":3,"sources":["a.js"],"names":[],"mappings":"IAEA;AAFA"}`))
	if err != nil {
		t.Fatal(err)
	}
	if tok, ok := m.Lookup(0, 4); !ok || tok.Line != 2 {
		t.Errorf("0:4 = %+v, %v", tok, ok)
	}
	if tok, ok := m.Lookup(1, 0); !ok || tok.Line != 0 {
		t.Errorf("1:0 = %+v, %v", tok, ok)
	}
}

func TestParseRejects(t *testing.T) {
	for name, src := range map[string]string{
		"not JSON":            `{`,
		"version 2":           `{"version":2,"sources":[],"mappings":""}`,
		"bad character":       `{"version":3,"sources":["a.js"],"mappings":"A!AA"}`,
		"unfinished number":   `{"version":3,"sources":["a.js"],"mappings":"g"}`,
		"two fields":          `{"version":3,"sources":["a.js"],"mappings":"AA"}`,
		"unknown source":      `{"version":3,"sources":["a.js"],"mappings":"ACAA"}`,
		"unknown name":        `{"version":3,"sources":["a.js"],"names":[],"mappings":"AAAAA"}`,
		"sections by URL":     `{"version":3,"sections":[{"offset":{"line":0,"column":0},"url":"a.map"}]}`,
		"nested sections":     `{"version":3,"sections":[{"offset":{"line":0,"column":0},"map":{"sections":[{"offset":{"line":0,"column":0},"map":{}}]}}]}`,
		"too many fields":     `{"version":3,"sources":["a.js"],"names":["x"],"mappings":"AAAAAA"}`,
		"number past 32 bits": `{"version":3,"sources":["a.js"],"mappings":"ggggggE,AAAA"}`,
		"huge number":         `{"version":3,"sources":["a.js"],"mappings":"gggggggB"}`,
	} {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
}
