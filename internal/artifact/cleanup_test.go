package artifact_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/artifact"
	"github.com/traceletsh/tracelet/internal/blob"
	"github.com/traceletsh/tracelet/internal/store"
)

const day = 24 * time.Hour

// cleaning gives the env a clock it can move and a cleaner on it.
func (e *env) cleaning(now *time.Time) *artifact.Cleaner {
	clock := func() time.Time { return *now }
	e.st.SetClock(clock)
	return &artifact.Cleaner{
		Store: e.st, Blobs: e.blobs, Logger: slog.New(slog.DiscardHandler), Retention: 90 * day, Expiry: day, Now: clock,
	}
}

func (e *env) clean(c *artifact.Cleaner) {
	e.t.Helper()
	if err := c.Clean(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
}

func build(t *testing.T, app string) []byte {
	return bundle(t, map[string]string{
		"_/_/vendor.js": `{"url":"~/vendor.js","type":"minified_source"}`,
		"_/_/app.js":    `{"url":"~/app.js","type":"minified_source"}`,
	}, map[string][]byte{"_/_/vendor.js": []byte("var vendor=1;"), "_/_/app.js": []byte(app)})
}

func TestCleanupDeletesUnusedBundles(t *testing.T) {
	e := newEnv(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c := e.cleaning(&now)
	used := e.upload(build(t, "var app=1;"), e.web.ID)
	e.upload(build(t, "var app=2;"), e.web.ID)
	now = now.Add(80 * day)
	if err := e.st.TouchArtifactBundles(t.Context(), []int64{used.Bundle.ID}, now); err != nil {
		t.Fatal(err)
	}

	now = now.Add(11 * day)
	e.clean(c)
	if n := e.count(`SELECT count(*) FROM artifact_bundles`); n != 1 {
		t.Fatalf("%d bundles, want the one used 11 days ago", n)
	}
	// The other bundle's own file waits a day before it is deleted.
	if n := e.count(`SELECT count(*) FROM blob_data WHERE key LIKE 'sourcemaps/%'`); n != 3 {
		t.Fatalf("%d stored files right after the bundle went", n)
	}
	now = now.Add(day + time.Minute)
	e.clean(c)
	if n := e.count(`SELECT count(*) FROM blobs`); n != 2 {
		t.Fatalf("%d blobs, want vendor.js and the used app.js", n)
	}
	if n := e.count(`SELECT count(*) FROM blob_data WHERE key LIKE 'sourcemaps/%'`); n != 2 {
		t.Fatalf("%d stored files", n)
	}
}

func TestCleanupDeletesBundlesWithoutProjects(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	c := e.cleaning(&now)
	e.upload(build(t, "var app=1;"), e.web.ID)
	shared := e.upload(build(t, "var app=2;"), e.web.ID, e.api.ID)
	if err := e.st.DeleteProject(t.Context(), e.web.ID); err != nil {
		t.Fatal(err)
	}
	e.clean(c)
	if n := e.count(`SELECT count(*) FROM artifact_bundles`); n != 1 {
		t.Fatalf("%d bundles, want only the one shared with the other project", n)
	}
	if n := e.count(`SELECT count(*) FROM artifact_bundles WHERE id = ?`, shared.Bundle.ID); n != 1 {
		t.Fatal("the shared bundle was deleted")
	}
}

func TestCleanupDeletesUnfinishedUploads(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	c := e.cleaning(&now)
	archive := build(t, "var app=1;")
	chunks, sums := split(archive, 500)
	for i, ch := range chunks {
		if err := e.svc.SaveChunk(t.Context(), e.org.ID, sums[i], ch); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(day - time.Minute)
	e.clean(c)
	if n := e.count(`SELECT count(*) FROM upload_chunks`); n != len(sums) {
		t.Fatalf("%d chunks left before they expired", n)
	}
	now = now.Add(2 * time.Minute)
	e.clean(c)
	if n := e.count(`SELECT count(*) FROM upload_chunks`); n != 0 {
		t.Fatalf("%d chunks left", n)
	}
	if n := e.count(`SELECT count(*) FROM blob_data WHERE key LIKE 'uploads/%'`); n != 0 {
		t.Fatalf("%d chunk bytes left", n)
	}
	if res := e.upload(archive, e.web.ID); res.State != artifact.StateOK {
		t.Fatalf("uploading again = %+v", res)
	}
}

// A chunk whose bytes went while its record stayed is asked for again rather than failing.
func TestAssembleAsksForLostChunks(t *testing.T) {
	e := newEnv(t)
	archive := build(t, "var app=1;")
	chunks, sums := split(archive, 500)
	for i, ch := range chunks {
		if err := e.svc.SaveChunk(t.Context(), e.org.ID, sums[i], ch); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.blobs.Delete(t.Context(), blob.ChunkKey(e.org.ID, sums[0])); err != nil {
		t.Fatal(err)
	}
	req := artifact.AssembleRequest{OrganizationID: e.org.ID, Checksum: sha1Hex(archive), Chunks: sums, ProjectIDs: []int64{e.web.ID}}
	if res := e.assemble(req); res.State != artifact.StateNotFound || len(res.Missing) != 1 || res.Missing[0] != sums[0] {
		t.Fatalf("assemble = %+v, want the lost chunk missing", res)
	}
	if err := e.svc.SaveChunk(t.Context(), e.org.ID, sums[0], chunks[0]); err != nil {
		t.Fatal(err)
	}
	if res := e.assemble(req); res.State != artifact.StateOK {
		t.Fatalf("assemble = %+v", res)
	}
}

// unusedFiles uploads a bundle and removes it, leaving its files unused since now.
func (e *env) unusedFiles(c *artifact.Cleaner, app string) {
	e.t.Helper()
	res := e.upload(build(e.t, app), e.web.ID)
	if err := e.st.RemoveProjectBundle(e.t.Context(), e.web.ID, res.Bundle.ID); err != nil {
		e.t.Fatal(err)
	}
	e.clean(c)
}

func TestUploadKeepsFilesFromCleanup(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	c := e.cleaning(&now)
	e.unusedFiles(c, "var app=1;")
	now = now.Add(day / 2)
	e.upload(build(t, "var app=1;"), e.web.ID)
	now = now.Add(day)
	e.clean(c)
	if n := e.count(`SELECT count(*) FROM blob_data WHERE key LIKE 'sourcemaps/%'`); n != 2 {
		t.Fatalf("%d stored files, want both kept by the new upload", n)
	}
}

// signal sends on c for each record logged: the upload logs when it waits for a deletion.
type signal struct{ c chan struct{} }

func (s signal) Enabled(context.Context, slog.Level) bool { return true }
func (s signal) Handle(context.Context, slog.Record) error {
	select {
	case s.c <- struct{}{}:
	default:
	}
	return nil
}
func (s signal) WithAttrs([]slog.Attr) slog.Handler { return s }
func (s signal) WithGroup(string) slog.Handler      { return s }

// A file the janitor is deleting is stored again by an upload, once the deletion is over.
func TestUploadWaitsForDeletion(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	c := e.cleaning(&now)
	e.unusedFiles(c, "var app=1;")
	now = now.Add(2 * day)
	claimed, err := e.st.ClaimUnusedBlobs(t.Context(), now.Add(-day), 10)
	if err != nil || len(claimed) != 2 {
		t.Fatalf("claimed %+v, %v", claimed, err)
	}
	e.svc.BusyWait = 20 * time.Millisecond
	waiting := make(chan struct{}, 10)
	e.svc.Logger = slog.New(signal{waiting})
	done := make(chan error)
	go func() {
		<-waiting
		keys := []string{blob.FileKey(e.org.ID, claimed[0].SHA256), blob.FileKey(e.org.ID, claimed[1].SHA256)}
		done <- errors.Join(e.blobs.Delete(t.Context(), keys...), e.st.DeleteBlobs(t.Context(), claimed))
	}()
	res := e.upload(build(t, "var app=1;"), e.web.ID)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if res.State != artifact.StateOK {
		t.Fatalf("upload = %+v", res)
	}
	if n := e.count(`SELECT count(*) FROM blob_data WHERE key LIKE 'sourcemaps/%'`); n != 2 {
		t.Fatalf("%d stored files after the upload", n)
	}
	if n := e.count(`SELECT count(*) FROM blobs WHERE NOT deleting AND unused_since IS NULL`); n != 2 {
		t.Fatalf("%d usable blobs", n)
	}
}

// An upload gives up on a file whose deletion does not finish, as when a janitor stopped
// halfway, and says so; the next janitor run finishes the deletion.
func TestUploadGivesUpOnStuckDeletion(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	c := e.cleaning(&now)
	e.unusedFiles(c, "var app=1;")
	now = now.Add(2 * day)
	if _, err := e.st.ClaimUnusedBlobs(t.Context(), now.Add(-day), 10); err != nil {
		t.Fatal(err)
	}
	e.svc.BusyWait = time.Millisecond
	if res := e.upload(build(t, "var app=1;"), e.web.ID); res.State != artifact.StateError || !strings.Contains(res.Detail, "being deleted") {
		t.Fatalf("upload = %+v", res)
	}
	e.clean(c)
	if res := e.upload(build(t, "var app=1;"), e.web.ID); res.State != artifact.StateOK {
		t.Fatalf("upload after the janitor ran = %+v", res)
	}
}

// A bundle cannot take a file it did not store again once that file is being deleted or gone.
func TestBundleRefusesDeletedFiles(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	c := e.cleaning(&now)
	e.unusedFiles(c, "var app=1;")
	now = now.Add(2 * day)
	claimed, err := e.st.ClaimUnusedBlobs(t.Context(), now.Add(-day), 10)
	if err != nil || len(claimed) != 2 {
		t.Fatalf("claimed %+v, %v", claimed, err)
	}
	reuse := func() error {
		_, err := e.st.CreateArtifactBundle(t.Context(), store.NewArtifactBundle{
			OrganizationID: e.org.ID, Checksum: strings.Repeat("a", 40), ProjectIDs: []int64{e.web.ID},
			Files: []store.NewArtifactFile{{Path: "a.js", URL: "~/a.js", Type: "minified_source", SHA256: claimed[0].SHA256, Size: 1}},
		})
		return err
	}
	if err := reuse(); !errors.Is(err, store.ErrBlobUnavailable) {
		t.Fatalf("reusing a file being deleted: %v", err)
	}
	if err := e.st.DeleteBlobs(t.Context(), claimed); err != nil {
		t.Fatal(err)
	}
	if err := reuse(); !errors.Is(err, store.ErrBlobUnavailable) {
		t.Fatalf("reusing a deleted file: %v", err)
	}
	if n := e.count(`SELECT count(*) FROM artifact_bundles`); n != 0 {
		t.Fatalf("%d bundles", n)
	}
}

func TestAssembleLimitsFiles(t *testing.T) {
	e := newEnv(t)
	e.svc.MaxFiles = 1
	if res := e.upload(build(t, "var app=1;"), e.web.ID); res.State != artifact.StateError || !strings.Contains(res.Detail, "2 files") {
		t.Fatalf("too many files = %+v", res)
	}
	e.svc.MaxFiles, e.svc.MaxFileSize = 0, int64(len("var vendor=1;"))
	if res := e.upload(build(t, "var app=12345;"), e.web.ID); res.State != artifact.StateError || !strings.Contains(res.Detail, "_/_/app.js is larger") {
		t.Fatalf("too large a file = %+v", res)
	}
}
