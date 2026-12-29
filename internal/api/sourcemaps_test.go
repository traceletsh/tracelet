package api

import (
	"crypto/sha1" //nolint:gosec // sentry-cli's checksums
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/tracelet-sh/tracelet/internal/store"
)

// upload sends an archive as sentry-cli does, for the given projects.
func (c *cli) upload(archive []byte, projects ...string) {
	c.t.Helper()
	s := sha1.Sum(archive) //nolint:gosec // sentry-cli's checksums
	sum := hex.EncodeToString(s[:])
	body, ctype := multipartChunk(c.t, "file", sum, archive)
	if status, res := c.do(http.MethodPost, "/api/0/organizations/default/chunk-upload/", body, ctype); status != http.StatusOK {
		c.t.Fatalf("chunk upload = %d %v", status, res)
	}
	status, res := c.assemble(map[string]any{"checksum": sum, "chunks": []string{sum}, "projects": projects, "version": "1.0.0"})
	if status != http.StatusOK || res["state"] != "ok" {
		c.t.Fatalf("assemble = %d %v", status, res)
	}
}

func TestSourceMapBundles(t *testing.T) {
	c := newCLI(t)
	owner := c.owner
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", map[string]string{"name": "API", "platform": "node"})
	archive, err := os.ReadFile("../artifact/testdata/sentry-cli-2.zip")
	if err != nil {
		t.Fatal(err)
	}
	c.upload(archive, "web", "api")
	const web = "/api/v1/organizations/default/projects/web/sourcemaps"

	var page bundlePageJSON
	owner.expect(http.StatusOK, "GET", web, nil).decode(t, &page)
	if page.Count != 1 || len(page.Bundles) != 1 || page.NextCursor != nil {
		t.Fatalf("page = %+v", page)
	}
	b := page.Bundles[0]
	if b.Release != "1.0.0" || b.FileCount == 0 || b.Size != int64(len(archive)) || b.DebugIDs == 0 || b.Projects != 2 ||
		b.TokenName == nil || *b.TokenName != "CI" || b.LastUsedAt != nil {
		t.Fatalf("bundle = %+v", b)
	}
	if page.Size != b.Size {
		t.Fatalf("size = %d", page.Size)
	}

	var files bundleFilesJSON
	owner.expect(http.StatusOK, "GET", web+"/"+itoa(b.ID)+"/files", nil).decode(t, &files)
	if files.Total != b.FileCount || len(files.Files) != int(b.FileCount) {
		t.Fatalf("files = %+v", files)
	}
	for _, f := range files.Files {
		if !strings.HasPrefix(f.URL, "~/") || f.Size == 0 {
			t.Fatalf("file = %+v", f)
		}
	}
	owner.expect(http.StatusNotFound, "GET", web+"/999/files", nil)
	owner.expect(http.StatusBadRequest, "GET", web+"?cursor=x", nil)

	member := c.e.joinViaInvite(owner, "default", "member@acme.test", store.RoleMember)
	member.expect(http.StatusOK, "GET", web, nil)
	member.expect(http.StatusForbidden, "DELETE", web+"/"+itoa(b.ID), nil)

	// Removing it from one project leaves it with the other.
	owner.expect(http.StatusNoContent, "DELETE", web+"/"+itoa(b.ID), nil)
	owner.expect(http.StatusNotFound, "DELETE", web+"/"+itoa(b.ID), nil)
	owner.expect(http.StatusOK, "GET", web, nil).decode(t, &page)
	if page.Count != 0 || len(page.Bundles) != 0 {
		t.Fatalf("web after removing = %+v", page)
	}
	owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/api/sourcemaps", nil).decode(t, &page)
	if page.Count != 1 || page.Bundles[0].Projects != 1 {
		t.Fatalf("api after removing from web = %+v", page)
	}
	owner.expect(http.StatusNoContent, "DELETE", "/api/v1/organizations/default/projects/api/sourcemaps/"+itoa(b.ID), nil)
	sum := sha1.Sum(archive) //nolint:gosec // sentry-cli's checksums
	m, err := c.e.store.Membership(t.Context(), "default", owner.me().User.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.e.store.ArtifactBundleByChecksum(t.Context(), m.ID, hex.EncodeToString(sum[:])); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bundle after removing it from its last project: %v", err)
	}
}

func TestSourceMapSetup(t *testing.T) {
	c := newCLI(t)
	var guides []setupGuideJSON
	c.owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/web/sourcemaps/setup", nil).decode(t, &guides)
	if len(guides) != 2 || guides[0].ID != "vite" || guides[1].ID != "sentry-cli" {
		t.Fatalf("guides = %+v", guides)
	}
	vite := guides[0].Steps[1].Code
	for _, want := range []string{"url: 'http://tracelet.test'", "org: 'default'", "project: 'web'", "sourcemap: true"} {
		if !strings.Contains(vite, want) {
			t.Errorf("vite config lacks %q:\n%s", want, vite)
		}
	}
	cliSteps := guides[1].Steps
	if !strings.Contains(cliSteps[0].Code, "SENTRY_URL=http://tracelet.test\n") || !strings.Contains(cliSteps[2].Code, "--project web") {
		t.Errorf("sentry-cli steps = %+v", cliSteps)
	}

	c.owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", map[string]string{"name": "API", "platform": "node"})
	c.owner.expect(http.StatusOK, "GET", "/api/v1/organizations/default/projects/api/sourcemaps/setup", nil).decode(t, &guides)
	if guides[0].ID != "sentry-cli" {
		t.Fatalf("a Node.js project starts with %s", guides[0].ID)
	}
}
