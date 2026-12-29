package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/store"
)

func TestBuildReleases(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	api, err := e.s.CreateProject(ctx, e.org.ID, "API", "go")
	if err != nil {
		t.Fatal(err)
	}
	both := []int64{e.project.ID, api.ID}
	created := e.clock.now()

	if err := e.s.CreateRelease(ctx, both, "1.0"); err != nil {
		t.Fatal(err)
	}
	e.clock.advance(time.Hour)
	if err := e.s.CreateRelease(ctx, both, "1.0"); err != nil {
		t.Fatal(err)
	}
	rel, err := e.s.BuildRelease(ctx, e.org.ID, nil, "1.0")
	if err != nil || !rel.CreatedAt.Equal(created) || rel.ReleasedAt != nil || len(rel.Projects) != 2 || rel.Projects[0].Slug != "api" {
		t.Fatalf("release = %+v, %v", rel, err)
	}

	shipped := e.clock.now()
	if err := e.s.FinalizeRelease(ctx, e.org.ID, []int64{api.ID}, "1.0", shipped); err != nil {
		t.Fatal(err)
	}
	if rel, _ := e.s.BuildRelease(ctx, e.org.ID, []int64{e.project.ID}, "1.0"); rel.ReleasedAt != nil {
		t.Errorf("finalizing one project finalized another: %+v", rel)
	}
	if rel, _ := e.s.BuildRelease(ctx, e.org.ID, nil, "1.0"); rel.ReleasedAt == nil || !rel.ReleasedAt.Equal(shipped) {
		t.Errorf("finalized release = %+v", rel)
	}
	if err := e.s.FinalizeRelease(ctx, e.org.ID, nil, "2.0", shipped); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("finalizing an unknown release = %v", err)
	}
	if _, err := e.s.BuildRelease(ctx, e.org.ID+1, nil, "1.0"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("release of another organization = %v", err)
	}

	d, err := e.s.CreateDeploy(ctx, e.org.ID, nil, "1.0", store.Deploy{Environment: "production", FinishedAt: shipped})
	if err != nil || d.ID == 0 || d.Environment != "production" {
		t.Fatalf("deploy = %+v, %v", d, err)
	}
	var n int
	if err := e.d.Read.QueryRowContext(ctx, `SELECT COUNT(*) FROM deploys`).Scan(&n); err != nil || n != 2 {
		t.Errorf("deploys = %d, %v; want one per project", n, err)
	}
	if _, err := e.s.CreateDeploy(ctx, e.org.ID, nil, "2.0", store.Deploy{Environment: "production", FinishedAt: shipped}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deploying an unknown release = %v", err)
	}
}

// A build creating a release its events already reported must not move it later, or an
// issue resolved in it would count events of it as older than the fix.
func TestBuildReleaseKeepsFirstSeen(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	seen := e.clock.now().Add(-time.Hour)
	c := e.enqueue(e.project.ID, "ev1")
	ev := e.event(c[0], "h", seen)
	ev.Release = "1.0"
	e.save(ev)

	if err := e.s.CreateRelease(ctx, []int64{e.project.ID}, "1.0"); err != nil {
		t.Fatal(err)
	}
	releases, err := e.s.Releases(ctx, e.project.ID, 10)
	if err != nil || len(releases) != 1 || !releases[0].FirstSeenAt.Equal(seen) {
		t.Fatalf("releases = %+v, %v", releases, err)
	}
	if rel, _ := e.s.BuildRelease(ctx, e.org.ID, nil, "1.0"); !rel.CreatedAt.Equal(e.clock.now()) {
		t.Errorf("created = %v, want when the build created it", rel.CreatedAt)
	}
}
