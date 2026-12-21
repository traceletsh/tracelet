package store_test

import (
	"testing"
	"time"
)

func TestIssueValues(t *testing.T) {
	e := newIssueEnv(t)
	e.s.SetMaxTagValues(2)
	start := e.clock.now()
	send := func(id, env, release string, at time.Time, tags map[string]string) {
		c := e.enqueue(e.project.ID, id)
		ev := e.event(c[0], "checkout", at)
		ev.Environment, ev.Release, ev.Tags = env, release, tags
		e.save(ev)
	}
	send("a", "production", "1.0", start, map[string]string{"browser": "Chrome", "request_id": "r1"})
	send("b", "production", "1.1", start.Add(time.Hour), map[string]string{"browser": "Chrome", "request_id": "r2"})
	send("c", "staging", "", start.Add(-time.Hour), map[string]string{"browser": "Firefox", "request_id": "r3"})
	send("a", "development", "9.9", start, map[string]string{"browser": "Duplicate"})

	issue := e.issues()[0]
	type seen struct {
		n           int
		first, last time.Time
	}
	row := func(query string, args ...any) seen {
		t.Helper()
		var (
			s           seen
			first, last int64
		)
		err := e.d.Read.QueryRowContext(t.Context(), e.d.Rebind(query), args...).Scan(&s.n, &first, &last)
		if err != nil {
			t.Fatalf("%s %v: %v", query, args, err)
		}
		s.first, s.last = time.UnixMilli(first).UTC(), time.UnixMilli(last).UTC()
		return s
	}
	env := func(name string) seen {
		return row(`SELECT times_seen, first_seen_at, last_seen_at FROM issue_environments WHERE issue_id = ? AND environment = ?`, issue.ID, name)
	}
	if got := env("production"); got != (seen{2, start, start.Add(time.Hour)}) {
		t.Errorf("production = %+v", got)
	}
	if got := env("staging"); got.n != 1 || !got.first.Equal(start.Add(-time.Hour)) {
		t.Errorf("staging = %+v", got)
	}
	if got := row(`SELECT times_seen, first_seen_at, last_seen_at FROM issue_releases WHERE issue_id = ? AND release = ?`, issue.ID, "1.1"); got.n != 1 {
		t.Errorf("release 1.1 = %+v", got)
	}
	tag := func(k, v string) seen {
		return row(`SELECT times_seen, first_seen_at, last_seen_at FROM issue_tags WHERE issue_id = ? AND key = ? AND value = ?`, issue.ID, k, v)
	}
	if got := tag("browser", "Chrome"); got != (seen{2, start, start.Add(time.Hour)}) {
		t.Errorf("Chrome = %+v", got)
	}
	if got := tag("browser", "Firefox"); got.n != 1 {
		t.Errorf("Firefox = %+v", got)
	}

	// A duplicate event changes nothing, and a key past its bound takes no new values.
	for name, n := range map[string]int{
		`SELECT count(*) FROM issue_environments WHERE issue_id = ?`:                          2,
		`SELECT count(*) FROM issue_releases WHERE issue_id = ?`:                              2,
		`SELECT count(*) FROM issue_tags WHERE issue_id = ? AND key = 'browser'`:              2,
		`SELECT count(*) FROM issue_tags WHERE issue_id = ? AND key = 'request_id'`:           2,
		`SELECT count(*) FROM issue_tags WHERE issue_id = ? AND value IN ('r3', 'Duplicate')`: 0,
	} {
		if got := e.count(name, issue.ID); got != n {
			t.Errorf("%s: %d, want %d", name, got, n)
		}
	}

	// Values still count once a key is full.
	send("d", "production", "1.1", start.Add(2*time.Hour), map[string]string{"browser": "Firefox", "request_id": "r1"})
	if got := tag("request_id", "r1"); got.n != 2 || !got.last.Equal(start.Add(2*time.Hour)) {
		t.Errorf("r1 = %+v", got)
	}
	if got := tag("browser", "Firefox"); got.n != 2 {
		t.Errorf("Firefox = %+v", got)
	}
}
