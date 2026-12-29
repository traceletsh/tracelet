package sourcemap

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // sentry-cli's checksums
	"database/sql"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/artifact"
	"github.com/tracelet-sh/tracelet/internal/blob"
	"github.com/tracelet-sh/tracelet/internal/db"
	"github.com/tracelet-sh/tracelet/internal/db/dbtest"
	"github.com/tracelet-sh/tracelet/internal/event"
	"github.com/tracelet-sh/tracelet/internal/store"
)

type env struct {
	t       *testing.T
	d       *db.DB
	st      *store.Store
	blobs   blob.Store
	org     store.Organization
	project store.Project
	r       *Resolver
	now     time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	d := dbtest.Open(t)
	st := store.New(d)
	u, err := st.CreateUser(t.Context(), store.NewUser{Email: "owner@example.com", Name: "Owner", PasswordHash: "x"})
	if err != nil {
		t.Fatal(err)
	}
	org, err := st.CreateOrganization(t.Context(), "Acme", u.ID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.CreateProject(t.Context(), org.ID, "Web", "javascript")
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, d: d, st: st, blobs: blob.NewDatabase(d), org: org, project: p, now: time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)}
	e.r = e.resolver(st)
	return e
}

func (e *env) resolver(s Store) *Resolver {
	r := New(Options{Store: s, Blobs: e.blobs, Logger: slog.New(slog.DiscardHandler), CacheSize: 1 << 20, LookupTTL: time.Minute})
	r.now = func() time.Time { return e.now }
	return r
}

func (e *env) upload(archive []byte) {
	e.t.Helper()
	svc := &artifact.Service{Store: e.st, Blobs: e.blobs, Logger: slog.New(slog.DiscardHandler), MaxBundleSize: 1 << 20}
	sum := sha1.Sum(archive) //nolint:gosec // sentry-cli's checksums
	checksum := hex.EncodeToString(sum[:])
	if err := svc.SaveChunk(e.t.Context(), e.org.ID, checksum, archive); err != nil {
		e.t.Fatal(err)
	}
	res, err := svc.Assemble(e.t.Context(), artifact.AssembleRequest{
		OrganizationID: e.org.ID, Checksum: checksum, Chunks: []string{checksum}, ProjectIDs: []int64{e.project.ID},
	})
	if err != nil || res.State != artifact.StateOK {
		e.t.Fatalf("upload = %+v, %v", res, err)
	}
}

func (e *env) uploadFixture(name string) {
	e.t.Helper()
	b, err := os.ReadFile("../artifact/testdata/" + name)
	if err != nil {
		e.t.Fatal(err)
	}
	e.upload(b)
}

// zipOf builds a bundle of the given files and manifest.
func zipOf(t *testing.T, manifest string, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files["manifest.json"] = []byte(manifest)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(data)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func yes() *bool { b := true; return &b }

const appURL = "https://shop.example.com/assets/app.js"

// clickStack is the stack a browser gives for the esbuild app's error, oldest call first:
// the click handler calls checkout (c), whose map callback calls parsePrice (t), which throws.
func clickStack(url string, pos [4][2]int) *event.Stacktrace {
	f := func(fn string, p [2]int) event.Frame {
		return event.Frame{Filename: url, AbsPath: url, Function: fn, Lineno: p[0], Colno: p[1], InApp: yes()}
	}
	return &event.Stacktrace{Frames: []event.Frame{
		f("HTMLButtonElement.<anonymous>", pos[0]),
		f("c", pos[1]),
		{Filename: "<anonymous>", Function: "Array.map", InApp: yes()},
		f("", pos[2]),
		f("t", pos[3]),
	}}
}

var esbuildPositions = [4][2]int{{2, 246}, {2, 165}, {2, 172}, {2, 69}}

type want struct {
	filename, function string
	line, col          int
}

func check(t *testing.T, st *event.Stacktrace, wants map[int]want) {
	t.Helper()
	for i, w := range wants {
		f := st.Frames[i]
		if f.Filename != w.filename || f.Function != w.function || f.Lineno != w.line || f.Colno != w.col ||
			f.SourceMap == nil || f.SourceMap.Status != event.SourceMapResolved {
			t.Errorf("frame %d = %s %q %d:%d %+v; want %+v", i, f.Filename, f.Function, f.Lineno, f.Colno, f.SourceMap, w)
		}
	}
}

func TestResolveByRelease(t *testing.T) {
	e := newEnv(t)
	e.uploadFixture("sentry-cli-4.zip")
	st := clickStack(appURL, esbuildPositions)
	if err := e.r.Resolve(t.Context(), Input{ProjectID: e.project.ID, Release: "2.0.0", Stacktraces: []*event.Stacktrace{st}}); err != nil {
		t.Fatal(err)
	}
	check(t, st, map[int]want{
		// Nothing called the handler from mapped code, so it keeps the name it came with.
		0: {"src/main.js", "HTMLButtonElement.<anonymous>", 8, 3},
		1: {"src/main.js", "checkout", 4, 21},
		3: {"src/main.js", "", 4, 35},
		4: {"src/util.js", "parsePrice", 4, 11},
	})
	top := st.Frames[4]
	if top.AbsPath != "~/src/util.js" || top.ContextLine != "    throw new TypeError(`Cannot parse price: ${input}`)" ||
		len(top.PreContext) != 3 || len(top.PostContext) != 3 || top.SourceMap.URL != "~/assets/app.js.map" || !*top.InApp {
		t.Errorf("top frame = %+v", top)
	}
	if st.Frames[2].SourceMap != nil || st.Frames[2].Function != "Array.map" {
		t.Errorf("native frame = %+v", st.Frames[2])
	}
	if len(st.RawFrames) != 5 || st.RawFrames[4].Function != "t" || st.RawFrames[4].Colno != 69 || st.RawFrames[4].SourceMap != nil {
		t.Errorf("raw frames = %+v", st.RawFrames)
	}

	var used sql.NullInt64
	if err := e.d.Read.QueryRowContext(t.Context(), `SELECT last_used_at FROM artifact_bundles`).Scan(&used); err != nil || used.Int64 != db.Millis(e.now) {
		t.Errorf("last used = %v, %v", used, err)
	}
}

// TestResolveByDebugID resolves the Vite plugin's upload, which renames files to their debug
// IDs, so only the event's debug images can find them.
func TestResolveByDebugID(t *testing.T) {
	e := newEnv(t)
	e.uploadFixture("vite-plugin.zip")
	url := "https://shop.example.com/assets/index-oEs9xAHT.js"
	ev := &event.Event{
		ProjectID: e.project.ID, Platform: "javascript", Release: "other",
		DebugImages: []event.DebugImage{{Type: "sourcemap", CodeFile: url, DebugID: "777CE7A1B04746F7AFBA21FF54BEEF89"}},
		Exceptions:  []event.Exception{{Type: "TypeError", Stacktrace: clickStack(url, [4][2]int{{1, 1075}, {1, 1138}, {1, 1268}, {1, 1205}})}},
	}
	// Rolldown inlines parsePrice and leaves the functions it calls anonymous.
	for i := range ev.Exceptions[0].Stacktrace.Frames {
		if f := &ev.Exceptions[0].Stacktrace.Frames[i]; f.Function != "Array.map" {
			f.Function = ""
		}
	}
	if err := e.r.ResolveEvent(t.Context(), ev); err != nil {
		t.Fatal(err)
	}
	check(t, ev.Exceptions[0].Stacktrace, map[int]want{
		0: {"src/main.js", "", 7, 33},
		1: {"src/main.js", "", 4, 21},
		3: {"src/util.js", "", 7, 1},
		// Rolldown inlined parsePrice as an anonymous function; the source names it.
		4: {"src/util.js", "parsePrice", 4, 15},
	})
}

func TestResolveUnresolved(t *testing.T) {
	e := newEnv(t)
	e.uploadFixture("sentry-cli-4.zip")
	resolve := func(in Input) *event.Stacktrace {
		t.Helper()
		in.ProjectID = e.project.ID
		if err := e.r.Resolve(t.Context(), in); err != nil {
			t.Fatal(err)
		}
		return in.Stacktraces[0]
	}
	status := func(st *event.Stacktrace, i int) event.SourceMapStatus {
		if st.Frames[i].SourceMap == nil {
			return ""
		}
		return st.Frames[i].SourceMap.Status
	}

	st := resolve(Input{Release: "9.9.9", Stacktraces: []*event.Stacktrace{clickStack(appURL, esbuildPositions)}})
	if status(st, 4) != event.SourceMapNotFound || st.RawFrames != nil || st.Frames[4].Function != "t" {
		t.Errorf("another release = %+v", st.Frames[4])
	}
	st = resolve(Input{Stacktraces: []*event.Stacktrace{clickStack(appURL, esbuildPositions)}})
	if status(st, 4) != event.SourceMapNotFound {
		t.Errorf("no release and no debug ID = %+v", st.Frames[4])
	}
	st = resolve(Input{Release: "2.0.0", Stacktraces: []*event.Stacktrace{clickStack(appURL, [4][2]int{{2, 246}, {2, 0}, {2, 1}, {9, 1}})}})
	if status(st, 0) != event.SourceMapResolved || status(st, 1) != event.SourceMapNoLocation ||
		status(st, 3) != event.SourceMapNoMapping || status(st, 4) != event.SourceMapNoMapping || len(st.RawFrames) != 5 {
		t.Errorf("positions without mappings = %+v", st.Frames)
	}
	// A frame of a file served elsewhere still matches by its path under the site.
	st = resolve(Input{Release: "2.0.0", Stacktraces: []*event.Stacktrace{clickStack("https://cdn.example.net/shop/assets/app.js?v=3", esbuildPositions)}})
	if status(st, 4) != event.SourceMapResolved {
		t.Errorf("file on a CDN = %+v", st.Frames[4])
	}

	other := newEnv(t)
	st = clickStack(appURL, esbuildPositions)
	if err := other.r.Resolve(t.Context(), Input{ProjectID: other.project.ID, Release: "2.0.0", Stacktraces: []*event.Stacktrace{st}}); err != nil || st.Frames[4].SourceMap != nil {
		t.Errorf("project without uploads = %+v, %v", st.Frames[4], err)
	}
	ev := &event.Event{ProjectID: e.project.ID, Platform: "python", Release: "2.0.0", Stacktrace: clickStack(appURL, esbuildPositions)}
	if err := e.r.ResolveEvent(t.Context(), ev); err != nil || ev.Stacktrace.Frames[4].SourceMap != nil {
		t.Errorf("python event = %+v, %v", ev.Stacktrace.Frames[4], err)
	}
}

func TestResolveMissingAndInvalidMaps(t *testing.T) {
	e := newEnv(t)
	app := bundleFile(t, "sentry-cli-4.zip", "_/_/assets/app.js")
	e.upload(zipOf(t, `{"release":"1.0","files":{"app.js":{"url":"~/assets/app.js","type":"minified_source","headers":{"Sourcemap":"app.js.map"}}}}`,
		map[string][]byte{"app.js": app}))
	e.upload(zipOf(t, `{"release":"2.0","files":{"app.js":{"url":"~/assets/app.js","type":"minified_source"},"app.js.map":{"url":"~/assets/app.js.map","type":"source_map"}}}`,
		map[string][]byte{"app.js": app, "app.js.map": []byte(`{"version":3,"sources":["a.js"],"mappings":"!!"}`)}))

	for release, wantStatus := range map[string]event.SourceMapStatus{"1.0": event.SourceMapMissing, "2.0": event.SourceMapInvalid} {
		st := clickStack(appURL, esbuildPositions)
		if err := e.r.Resolve(t.Context(), Input{ProjectID: e.project.ID, Release: release, Stacktraces: []*event.Stacktrace{st}}); err != nil {
			t.Fatal(err)
		}
		if s := st.Frames[4].SourceMap; s == nil || s.Status != wantStatus || st.RawFrames != nil {
			t.Errorf("release %s = %+v, want %s", release, s, wantStatus)
		}
	}
}

type failingStore struct{ Store }

func (failingStore) ProjectHasArtifacts(context.Context, int64) (bool, error) {
	return false, errors.New("database unavailable")
}

func TestResolveStoreError(t *testing.T) {
	e := newEnv(t)
	r := e.resolver(failingStore{e.st})
	st := clickStack(appURL, esbuildPositions)
	err := r.Resolve(t.Context(), Input{ProjectID: e.project.ID, Release: "2.0.0", Stacktraces: []*event.Stacktrace{st}})
	if err == nil || st.Frames[4].SourceMap == nil || st.Frames[4].SourceMap.Status != event.SourceMapError || st.Frames[2].SourceMap != nil {
		t.Errorf("resolve = %v, frames %+v", err, st.Frames)
	}
}

func TestCandidates(t *testing.T) {
	for in, want := range map[string][]string{
		"https://a.example/static/js/app.js?v=1": {"https://a.example/static/js/app.js?v=1", "https://a.example/static/js/app.js", "~/static/js/app.js", "~/js/app.js", "~/app.js"},
		"/srv/app/dist/index.js":                 {"/srv/app/dist/index.js", "~/srv/app/dist/index.js", "~/app/dist/index.js", "~/dist/index.js", "~/index.js"},
		"app:///main.jsbundle":                   {"app:///main.jsbundle", "~/main.jsbundle"},
		"https://a.example":                      {"https://a.example"},
	} {
		if got := candidates(in); !slices.Equal(got, want) {
			t.Errorf("candidates(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPaths(t *testing.T) {
	for _, c := range []struct{ base, rel, resolved, display string }{
		{"~/assets/app.js.map", "../../src/util.js", "~/src/util.js", "src/util.js"},
		{"~/assets/app.js.map", "webpack://shop/./src/cart.ts", "webpack://shop/./src/cart.ts", "src/cart.ts"},
		{"https://a.example/js/app.js.map", "../src/a.js", "https://a.example/src/a.js", "src/a.js"},
		{"~/app.js.map", "../node_modules/react/index.js", "~/node_modules/react/index.js", "node_modules/react/index.js"},
		{"dist/app.js.map", "file:///home/ci/shop/src/a.js", "file:///home/ci/shop/src/a.js", "home/ci/shop/src/a.js"},
	} {
		if got := resolveURL(c.base, c.rel); got != c.resolved {
			t.Errorf("resolveURL(%q, %q) = %q, want %q", c.base, c.rel, got, c.resolved)
		}
		if got := displayPath(c.rel); got != c.display {
			t.Errorf("displayPath(%q) = %q, want %q", c.rel, got, c.display)
		}
	}
}
