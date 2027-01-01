package store_test

import (
	"testing"
	"time"
)

func TestProjectsActivity(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	quiet, _ := e.s.CreateProject(ctx, e.org.ID, "Worker", "go")

	old := e.enqueue(e.project.ID, "old")
	e.save(e.event(old[0], "a", e.clock.now()))
	e.clock.advance(48 * time.Hour)
	now := e.clock.now()
	fresh := e.enqueue(e.project.ID, "new1", "new2")
	e.save(e.event(fresh[0], "a", now), e.event(fresh[1], "b", now))
	e.insertSpans(
		e.span(e.project.ID, "t1", 0, 0, "GET /", now.Add(-time.Hour), time.Second),
		e.span(e.project.ID, "t1", 1, 0, "query", now.Add(-time.Hour), time.Millisecond),
		e.span(e.project.ID, "t2", 0, 0, "GET /old", now.Add(-30*time.Hour), time.Second),
	)
	e.insertLogs(e.log(e.project.ID, now.Add(-time.Minute), 9, "hello"), e.log(e.project.ID, now.Add(-25*time.Hour), 9, "old"))

	got, err := e.s.ProjectsActivity(ctx, []int64{e.project.ID, quiet.ID}, now.Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if a := got[e.project.ID]; a.Errors != 2 || a.Traces != 1 || a.Logs != 1 {
		t.Errorf("shop = %+v", a)
	}
	if a, ok := got[quiet.ID]; ok {
		t.Errorf("worker = %+v", a)
	}
}
