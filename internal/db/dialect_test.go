package db

import (
	"strings"
	"testing"
	"time"
)

func TestRebind(t *testing.T) {
	tests := []struct {
		dialect Dialect
		in      string
		want    string
	}{
		{SQLite, "SELECT * FROM t WHERE a = ? AND b = ?", "SELECT * FROM t WHERE a = ? AND b = ?"},
		{Postgres, "SELECT * FROM t WHERE a = ? AND b = ?", "SELECT * FROM t WHERE a = $1 AND b = $2"},
		{Postgres, "SELECT 1", "SELECT 1"},
		{Postgres, "SELECT '?', ? FROM t", "SELECT '?', $1 FROM t"},
		{Postgres, "SELECT 'it''s ?', ?", "SELECT 'it''s ?', $1"},
		{Postgres, "INSERT INTO t (a, b, c) VALUES (?, ?, ?)", "INSERT INTO t (a, b, c) VALUES ($1, $2, $3)"},
	}
	for _, tc := range tests {
		if got := tc.dialect.Rebind(tc.in); got != tc.want {
			t.Errorf("%s.Rebind(%q) = %q, want %q", tc.dialect, tc.in, got, tc.want)
		}
	}
}

func TestMillisRoundTrip(t *testing.T) {
	in := time.Date(2026, 12, 17, 10, 30, 0, 123_456_789, time.FixedZone("CET", 3600))
	got := FromMillis(Millis(in))
	if !got.Equal(in.Truncate(time.Millisecond)) {
		t.Fatalf("round trip = %v, want %v", got, in.Truncate(time.Millisecond))
	}
	if got.Location() != time.UTC {
		t.Fatalf("location = %v, want UTC", got.Location())
	}
}

func TestParseURL(t *testing.T) {
	tests := []struct {
		in      string
		dialect Dialect
		dsn     string
	}{
		{"sqlite://data/tracelet.db", SQLite, "data/tracelet.db"},
		{"sqlite:///var/lib/tracelet/tracelet.db", SQLite, "/var/lib/tracelet/tracelet.db"},
		{"postgres://u:p@db:5432/tracelet?sslmode=disable", Postgres, "postgres://u:p@db:5432/tracelet?sslmode=disable"},
		{"postgresql://db/tracelet", Postgres, "postgresql://db/tracelet"},
	}
	for _, tc := range tests {
		got, err := parseURL(tc.in)
		if err != nil {
			t.Errorf("parseURL(%q): %v", tc.in, err)
			continue
		}
		if got.dialect != tc.dialect || got.dsn != tc.dsn {
			t.Errorf("parseURL(%q) = %+v", tc.in, got)
		}
	}

	for _, bad := range []string{"", "sqlite://", "sqlite://a.db?x=1", "mysql://u:secret@db/x", "data/tracelet.db"} {
		if _, err := parseURL(bad); err == nil {
			t.Errorf("parseURL(%q) succeeded, want error", bad)
		}
	}
}

func TestParseURLRedactsPassword(t *testing.T) {
	_, err := parseURL("mysql://user:secret@db/x")
	if err == nil {
		t.Fatal("expected error")
	}
	if got := err.Error(); strings.Contains(got, "secret") {
		t.Fatalf("error leaks password: %q", got)
	}
}
