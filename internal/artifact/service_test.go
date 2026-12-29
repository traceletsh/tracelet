package artifact_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha1" //nolint:gosec // sentry-cli's checksums
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/tracelet-sh/tracelet/internal/artifact"
	"github.com/tracelet-sh/tracelet/internal/blob"
	"github.com/tracelet-sh/tracelet/internal/db"
	"github.com/tracelet-sh/tracelet/internal/db/dbtest"
	"github.com/tracelet-sh/tracelet/internal/store"
)

type env struct {
	t        *testing.T
	d        *db.DB
	st       *store.Store
	blobs    blob.Store
	svc      *artifact.Service
	org      store.Organization
	web, api store.Project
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
	web, err := st.CreateProject(t.Context(), org.ID, "Web", "javascript")
	if err != nil {
		t.Fatal(err)
	}
	api, err := st.CreateProject(t.Context(), org.ID, "API", "node")
	if err != nil {
		t.Fatal(err)
	}
	blobs := blob.NewDatabase(d)
	svc := &artifact.Service{Store: st, Blobs: blobs, Logger: slog.New(slog.DiscardHandler), MaxBundleSize: 1 << 20}
	return &env{t: t, d: d, st: st, blobs: blobs, svc: svc, org: org, web: web, api: api}
}

func sha1Hex(b []byte) string {
	s := sha1.Sum(b) //nolint:gosec // sentry-cli's checksums
	return hex.EncodeToString(s[:])
}

// split cuts an archive into chunks of size bytes, as sentry-cli does with 8 MiB.
func split(data []byte, size int) (chunks [][]byte, sums []string) {
	for len(data) > 0 {
		n := min(size, len(data))
		chunks = append(chunks, data[:n])
		sums = append(sums, sha1Hex(data[:n]))
		data = data[n:]
	}
	return chunks, sums
}

func (e *env) upload(archive []byte, projects ...int64) artifact.AssembleResult {
	e.t.Helper()
	chunks, sums := split(archive, 500)
	req := artifact.AssembleRequest{OrganizationID: e.org.ID, Checksum: sha1Hex(archive), Chunks: sums, ProjectIDs: projects}
	res := e.assemble(req)
	if res.State == artifact.StateOK {
		return res
	}
	if res.State != artifact.StateNotFound || !slices.Equal(res.Missing, sums) {
		e.t.Fatalf("first assemble = %+v, want every chunk missing", res)
	}
	for i, c := range chunks {
		if err := e.svc.SaveChunk(e.t.Context(), e.org.ID, sums[i], c); err != nil {
			e.t.Fatal(err)
		}
	}
	return e.assemble(req)
}

func (e *env) assemble(req artifact.AssembleRequest) artifact.AssembleResult {
	e.t.Helper()
	res, err := e.svc.Assemble(e.t.Context(), req)
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func (e *env) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.d.Read.QueryRowContext(e.t.Context(), e.d.Rebind(query), args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

type fileRow struct {
	path, url, typ, debugID, sourcemap, sha string
}

func (e *env) files(bundleID int64) []fileRow {
	e.t.Helper()
	rows, err := e.d.Read.QueryContext(e.t.Context(), e.d.Rebind(`
		SELECT path, url, type, coalesce(debug_id, ''), coalesce(sourcemap, ''), sha256
		FROM artifact_files WHERE bundle_id = ? ORDER BY url`), bundleID)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []fileRow
	for rows.Next() {
		var f fileRow
		if err := rows.Scan(&f.path, &f.url, &f.typ, &f.debugID, &f.sourcemap, &f.sha); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, f)
	}
	return out
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The fixtures are real uploads of one small app, each with its own layout and header case.
func TestAssembleRealBundles(t *testing.T) {
	cases := []struct {
		file, release, bundleID, debugID, script, sourcemap string
	}{
		{"sentry-cli-2.zip", "1.0.0", "e384744b-e74f-50a9-becf-4c08ce7089b2", "f59daf65-068a-5e3f-985d-fce18ec0a37e", "~/assets/app.js", "app.js.map"},
		{"sentry-cli-4.zip", "2.0.0", "", "abe13fc1-ad2a-4231-9c05-9b75d9b2c044", "~/assets/app.js", "app.js.map"},
		{"vite-plugin.zip", "3.0.0", "", "777ce7a1-b047-46f7-afba-21ff54beef89",
			"~/777ce7a1-b047-46f7-afba-21ff54beef89-0.js", "777ce7a1-b047-46f7-afba-21ff54beef89-0.js.map"},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			e := newEnv(t)
			res := e.upload(fixture(t, c.file), e.web.ID)
			if res.State != artifact.StateOK || res.Bundle == nil {
				t.Fatalf("assemble = %+v", res)
			}
			b := res.Bundle
			if b.Release != c.release || b.Dist != "" || b.BundleID != c.bundleID || b.FileCount != 2 ||
				!slices.Equal(b.ProjectIDs, []int64{e.web.ID}) {
				t.Fatalf("bundle = %+v", b)
			}
			files := e.files(b.ID)
			if len(files) != 2 {
				t.Fatalf("files = %+v", files)
			}
			script, sourceMap := files[0], files[1]
			if script.url != c.script || script.typ != artifact.TypeMinifiedSource || script.debugID != c.debugID ||
				script.sourcemap != c.sourcemap {
				t.Errorf("script = %+v", script)
			}
			if sourceMap.url != c.script+".map" || sourceMap.typ != artifact.TypeSourceMap || sourceMap.debugID != c.debugID ||
				sourceMap.sourcemap != "" {
				t.Errorf("source map = %+v", sourceMap)
			}
			stored, err := e.blobs.Get(t.Context(), blob.FileKey(e.org.ID, sourceMap.sha))
			if err != nil {
				t.Fatal(err)
			}
			raw, err := artifact.Decompress(stored)
			if err != nil || !strings.Contains(string(raw), `"mappings"`) {
				t.Fatalf("stored source map = %.80q, %v", raw, err)
			}
			if n := e.count(`SELECT count(*) FROM upload_chunks`); n != 0 {
				t.Errorf("%d chunks left after assembly", n)
			}
			if n := e.count(`SELECT count(*) FROM blob_data WHERE key LIKE '%/chunks/%'`); n != 0 {
				t.Errorf("%d chunk bytes left after assembly", n)
			}
		})
	}
}

func TestAssembleAgain(t *testing.T) {
	e := newEnv(t)
	archive := fixture(t, "sentry-cli-2.zip")
	first := e.upload(archive, e.web.ID)
	again := e.upload(archive, e.api.ID)
	if again.State != artifact.StateOK || again.Bundle.ID != first.Bundle.ID {
		t.Fatalf("again = %+v", again)
	}
	b, err := e.st.ArtifactBundleByChecksum(t.Context(), e.org.ID, first.Bundle.Checksum)
	if err != nil || !slices.Equal(b.ProjectIDs, []int64{e.web.ID, e.api.ID}) {
		t.Fatalf("bundle after uploading for another project = %+v, %v", b, err)
	}
	if n := e.count(`SELECT count(*) FROM artifact_bundles`); n != 1 {
		t.Fatalf("%d bundles", n)
	}
}

// Builds that change one file upload every other file again; those are stored once.
func TestAssembleSharesFiles(t *testing.T) {
	e := newEnv(t)
	vendor := []byte("var vendor=1;\n//# sourceMappingURL=vendor.js.map\n")
	build := func(app string) []byte {
		return bundle(t, map[string]string{
			"_/_/vendor.js": `{"url":"~/vendor.js","type":"minified_source"}`,
			"_/_/app.js":    `{"url":"~/app.js","type":"minified_source"}`,
		}, map[string][]byte{"_/_/vendor.js": vendor, "_/_/app.js": []byte(app)})
	}
	e.upload(build("var app=1;"), e.web.ID)
	e.upload(build("var app=2;"), e.web.ID)
	if n := e.count(`SELECT count(*) FROM blobs`); n != 3 {
		t.Fatalf("%d blobs, want 3: one vendor.js and two app.js", n)
	}
	if n := e.count(`SELECT count(*) FROM blob_data WHERE key LIKE '%/files/%'`); n != 3 {
		t.Fatalf("%d stored files, want 3", n)
	}
	if n := e.count(`SELECT count(*) FROM artifact_files`); n != 4 {
		t.Fatalf("%d bundle files, want 4", n)
	}
}

func TestAssembleUsesReleaseGiven(t *testing.T) {
	e := newEnv(t)
	archive := fixture(t, "sentry-cli-4.zip")
	_, sums := split(archive, 1<<20)
	for _, c := range sums {
		if err := e.svc.SaveChunk(t.Context(), e.org.ID, c, archive); err != nil {
			t.Fatal(err)
		}
	}
	res := e.assemble(artifact.AssembleRequest{
		OrganizationID: e.org.ID, Checksum: sha1Hex(archive), Chunks: sums, ProjectIDs: []int64{e.web.ID},
		Release: "2.0.1", Dist: "web",
	})
	if res.State != artifact.StateOK || res.Bundle.Release != "2.0.1" || res.Bundle.Dist != "web" {
		t.Fatalf("assemble = %+v", res)
	}
}

func TestSaveChunkChecks(t *testing.T) {
	e := newEnv(t)
	data := []byte("chunk")
	for name, c := range map[string]struct {
		sum  string
		data []byte
	}{
		"not a sha1":    {"abc", data},
		"wrong content": {sha1Hex([]byte("other")), data},
		"too large":     {sha1Hex(make([]byte, artifact.ChunkSize+1)), make([]byte, artifact.ChunkSize+1)},
	} {
		if err := e.svc.SaveChunk(t.Context(), e.org.ID, c.sum, c.data); !errors.As(err, new(*artifact.Error)) {
			t.Errorf("%s: err = %v, want an upload error", name, err)
		}
	}
}

func TestAssembleRejects(t *testing.T) {
	e := newEnv(t)
	good := fixture(t, "sentry-cli-2.zip")
	cases := map[string]struct {
		archive []byte
		want    string
	}{
		"not a zip":        {[]byte("not a zip archive at all"), "not a zip archive"},
		"no manifest":      {zipOf(t, map[string][]byte{"a.js": []byte("x")}), "no manifest.json"},
		"bad manifest":     {zipOf(t, map[string][]byte{"manifest.json": []byte("{")}), "not valid JSON"},
		"empty manifest":   {zipOf(t, map[string][]byte{"manifest.json": []byte(`{"files":{}}`)}), "lists no files"},
		"missing file":     {bundle(t, map[string]string{"_/_/a.js": `{"url":"~/a.js","type":"minified_source"}`}, nil), "does not have"},
		"file without url": {bundle(t, map[string]string{"_/_/a.js": `{"type":"minified_source"}`}, map[string][]byte{"_/_/a.js": []byte("x")}), "no url"},
		"zip bomb": {bundle(t, map[string]string{"_/_/a.js": `{"url":"~/a.js","type":"minified_source"}`},
			map[string][]byte{"_/_/a.js": bytes.Repeat([]byte("a"), 50<<20)}), "unpacks to more"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			res := e.upload(c.archive, e.web.ID)
			if res.State != artifact.StateError || !strings.Contains(res.Detail, c.want) {
				t.Fatalf("assemble = %+v, want an error mentioning %q", res, c.want)
			}
		})
	}

	_, sums := split(good, 500)
	for name, req := range map[string]artifact.AssembleRequest{
		"bad checksum": {Checksum: "x", Chunks: sums, ProjectIDs: []int64{e.web.ID}},
		"bad chunk":    {Checksum: sha1Hex(good), Chunks: []string{"x"}, ProjectIDs: []int64{e.web.ID}},
		"no project":   {Checksum: sha1Hex(good), Chunks: sums},
		"no chunks":    {Checksum: sha1Hex(good), ProjectIDs: []int64{e.web.ID}},
	} {
		req.OrganizationID = e.org.ID
		if res := e.assemble(req); res.State != artifact.StateError {
			t.Errorf("%s: assemble = %+v", name, res)
		}
	}

	chunks, sums := split(good, 500)
	for i, c := range chunks {
		if err := e.svc.SaveChunk(t.Context(), e.org.ID, sums[i], c); err != nil {
			t.Fatal(err)
		}
	}
	slices.Reverse(sums)
	res := e.assemble(artifact.AssembleRequest{OrganizationID: e.org.ID, Checksum: sha1Hex(good), Chunks: sums, ProjectIDs: []int64{e.web.ID}})
	if res.State != artifact.StateError || !strings.Contains(res.Detail, "do not add up") {
		t.Fatalf("chunks out of order = %+v", res)
	}

	e.svc.MaxBundleSize = 100
	res = e.upload(fixture(t, "sentry-cli-4.zip"), e.web.ID)
	if res.State != artifact.StateError || !strings.Contains(res.Detail, "more than the 100") {
		t.Fatalf("too large = %+v", res)
	}
}

// Chunks of one organization do not count for another, so uploads reveal nothing across them.
func TestChunksStayInTheirOrganization(t *testing.T) {
	e := newEnv(t)
	archive := fixture(t, "sentry-cli-2.zip")
	sum := sha1Hex(archive)
	if err := e.svc.SaveChunk(t.Context(), e.org.ID, sum, archive); err != nil {
		t.Fatal(err)
	}
	u, _ := e.st.CreateUser(t.Context(), store.NewUser{Email: "other@example.com", Name: "Other", PasswordHash: "x"})
	other, err := e.st.CreateOrganization(t.Context(), "Other", u.ID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.st.CreateProject(t.Context(), other.ID, "Web", "javascript")
	if err != nil {
		t.Fatal(err)
	}
	res := e.assemble(artifact.AssembleRequest{OrganizationID: other.ID, Checksum: sum, Chunks: []string{sum}, ProjectIDs: []int64{p.ID}})
	if res.State != artifact.StateNotFound {
		t.Fatalf("another organization's chunk counted: %+v", res)
	}
}

func TestNormalizeDebugID(t *testing.T) {
	for in, want := range map[string]string{
		"F59DAF65-068A-5E3F-985D-FCE18EC0A37E": "f59daf65-068a-5e3f-985d-fce18ec0a37e",
		"f59daf65068a5e3f985dfce18ec0a37e":     "f59daf65-068a-5e3f-985d-fce18ec0a37e",
		"not-a-debug-id":                       "",
		"":                                     "",
	} {
		if got := artifact.NormalizeDebugID(in); got != want {
			t.Errorf("NormalizeDebugID(%q) = %q, want %q", in, got, want)
		}
	}
}

func bundle(t *testing.T, files map[string]string, contents map[string][]byte) []byte {
	t.Helper()
	var entries []string
	for path, info := range files {
		entries = append(entries, `"`+path+`":`+info)
	}
	slices.Sort(entries)
	all := map[string][]byte{"manifest.json": []byte(`{"files":{` + strings.Join(entries, ",") + `}}`)}
	for k, v := range contents {
		all[k] = v
	}
	return zipOf(t, all)
}

func zipOf(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(files[name]); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
