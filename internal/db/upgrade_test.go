package db_test

import (
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/traceletsh/tracelet/internal/db"
	"github.com/traceletsh/tracelet/internal/db/dbtest"
	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/store"
)

const v020 = 15

func TestUpgradeFromV020(t *testing.T) {
	ctx := t.Context()
	d, err := db.Open(ctx, dbtest.Config(dbtest.URL(t)))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := d.MigrateTo(ctx, v020); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	ms := at.UnixMilli()
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	// v0.2.0 stored events without a format version.
	legacy := enc.EncodeAll([]byte(`{"event_id":"0123456789abcdef0123456789abcdef","timestamp":"2026-12-01T10:00:00Z","level":"error","message":"boom"}`), nil)
	payload, err := event.Encode(&event.Event{EventID: "1123456789abcdef0123456789abcdef", Timestamp: at, Level: event.LevelError, Message: "boom"})
	if err != nil {
		t.Fatal(err)
	}
	project := `(SELECT id FROM projects WHERE slug = 'shop')`
	issue := `(SELECT id FROM issues WHERE number = 1)`
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users (email, name, password_hash, created_at, updated_at) VALUES ('owner@acme.test', 'Owner', 'x', ?, ?)`, []any{ms, ms}},
		{`INSERT INTO organizations (slug, name, retention_days, created_at, updated_at) VALUES ('acme', 'Acme', 30, ?, ?)`, []any{ms, ms}},
		{`INSERT INTO organization_members (organization_id, user_id, role, created_at)
			SELECT o.id, u.id, 'owner', ? FROM organizations o, users u`, []any{ms}},
		{`INSERT INTO projects (organization_id, slug, name, platform, created_at, updated_at)
			SELECT id, 'shop', 'Shop', 'python', ?, ? FROM organizations`, []any{ms, ms}},
		{`INSERT INTO project_keys (project_id, public_key, label, is_active, created_at, updated_at)
			VALUES (` + project + `, '0123456789abcdef0123456789abcdef', 'Default', TRUE, ?, ?)`, []any{ms, ms}},
		{`INSERT INTO issue_counters (project_id, last_number) VALUES (` + project + `, 1)`, nil},
		{`INSERT INTO releases (project_id, version, first_seen_at, last_seen_at) VALUES (` + project + `, 'shop@1.0', ?, ?)`, []any{ms, ms}},
		{`INSERT INTO issues (project_id, number, type, title, culprit, level, priority, platform, metadata,
			first_seen_at, last_seen_at, times_seen, users_seen, first_release, last_release, grouping_version, created_at, updated_at)
			VALUES (` + project + `, 1, 'error', 'ValueError: boom', 'app in checkout', 'error', 'high', 'python', '{}',
			?, ?, 1, 0, 'shop@1.0', 'shop@1.0', 1, ?, ?)`, []any{ms, ms, ms, ms}},
		{`INSERT INTO issue_hashes (project_id, hash, issue_id, created_at) VALUES (` + project + `, 'h1', ` + issue + `, ?)`, []any{ms}},
		{`INSERT INTO issues (project_id, number, type, title, culprit, level, priority, platform, metadata,
			first_seen_at, last_seen_at, times_seen, users_seen, grouping_version, created_at, updated_at)
			VALUES (` + project + `, 2, 'default', 'Payment failed', '', 'warning', 'low', 'python', '{}', ?, ?, 1, 0, 1, ?, ?)`, []any{ms, ms, ms, ms}},
		{`INSERT INTO events (project_id, issue_id, event_id, timestamp, received_at, level, title, release, payload)
			VALUES (` + project + `, ` + issue + `, '0123456789abcdef0123456789abcdef', ?, ?, 'error', 'ValueError: boom', 'shop@1.0', ?)`, []any{ms, ms, legacy}},
		{`INSERT INTO issue_hourly (issue_id, hour, count) VALUES (` + issue + `, ?, 1)`, []any{at.Truncate(time.Hour).UnixMilli()}},
		{`INSERT INTO issue_tags (issue_id, key, value, times_seen, first_seen_at, last_seen_at)
			VALUES (` + issue + `, 'browser', 'Firefox', 1, ?, ?)`, []any{ms, ms}},
	} {
		if _, err := d.Write.ExecContext(ctx, d.Rebind(q.sql), q.args...); err != nil {
			t.Fatalf("%s: %v", q.sql, err)
		}
	}

	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	s := store.New(d)
	s.SetClock(func() time.Time { return at.Add(time.Hour) })
	m, err := s.Membership(ctx, "acme", 1)
	if err != nil || m.Role != store.RoleOwner || m.RetentionDays == nil || *m.RetentionDays != 30 {
		t.Fatalf("membership = %+v, %v", m, err)
	}
	keys, err := s.ProjectKeys(ctx, 1)
	if err != nil || len(keys) != 1 || !keys[0].Active {
		t.Fatalf("keys = %+v, %v", keys, err)
	}
	tags, err := s.IssueTagValues(ctx, 1, "browser", 10)
	if err != nil || len(tags.Values) != 1 || tags.Values[0].Value != "Firefox" {
		t.Fatalf("tags = %+v, %v", tags, err)
	}

	queued := []store.QueuedEvent{{ProjectID: 1, Kind: store.KindEvent, EventID: "1123456789abcdef0123456789abcdef", Payload: []byte(`{}`), ReceivedAt: at.Add(time.Hour)}}
	if err := s.EnqueueEvents(ctx, queued); err != nil {
		t.Fatal(err)
	}
	claimed, err := s.ClaimEvents(ctx, store.KindEvent, "test", 1, time.Minute)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claimed %+v, %v", claimed, err)
	}
	later := at.Add(time.Hour)
	if _, err := s.SaveEvents(ctx, []store.NewEvent{{
		QueueID: claimed[0].ID, ProjectID: 1, EventID: claimed[0].EventID, Hash: "h1", GroupingVersion: 1,
		Type: "error", Title: "ValueError: boom", Culprit: "app in checkout", Metadata: `{}`, Level: "error",
		Platform: "python", Timestamp: later, ReceivedAt: later, Release: "shop@1.0", Payload: payload,
	}}); err != nil {
		t.Fatal(err)
	}
	issues, err := s.Issues(ctx, 1)
	if err != nil || len(issues) != 2 {
		t.Fatalf("issues = %+v, %v", issues, err)
	}
	byNumber := map[int64]store.Issue{}
	for _, i := range issues {
		byNumber[i.Number] = i
	}
	if i := byNumber[1]; i.Type != "error" || i.TimesSeen != 2 || i.FirstRelease != "shop@1.0" {
		t.Fatalf("issue 1 = %+v", i)
	}
	if i := byNumber[2]; i.Type != "message" {
		t.Fatalf("issue 2 = %+v", i)
	}
	issues = []store.Issue{byNumber[1]}
	events, err := s.IssueEvents(ctx, issues[0].ID)
	if err != nil || len(events) != 2 {
		t.Fatalf("events = %d, %v", len(events), err)
	}
	for _, e := range events {
		if ev, err := event.Decode(e.Payload); err != nil || ev.Message != "boom" {
			t.Errorf("event %s = %+v, %v", e.EventID, ev, err)
		}
	}
}
