// Package dbtest gives each test its own fresh, migrated database. The kind of database comes
// from TRACELET_TEST_DATABASE_URL: unset means SQLite in a temp file; a Postgres URL means a
// throwaway schema per test in that database. `make test` runs the suite once for each.
package dbtest

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/config"
	"github.com/traceletsh/tracelet/internal/db"
)

const DatabaseURLEnv = "TRACELET_TEST_DATABASE_URL"

func Config(url string) config.Database {
	return config.Database{
		URL:             url,
		MaxOpenConns:    4,
		ConnMaxLifetime: time.Minute,
		ConnectTimeout:  10 * time.Second,
		BusyTimeout:     5 * time.Second,
	}
}

func Open(t *testing.T) *db.DB {
	t.Helper()
	return open(t, Config(URL(t)))
}

// URL returns the URL of a fresh, empty, unmigrated database that is removed after the test.
func URL(t *testing.T) string {
	t.Helper()
	base := os.Getenv(DatabaseURLEnv)
	if base == "" {
		return "sqlite://" + filepath.Join(t.TempDir(), "test.db")
	}
	return withSchema(t, base)
}

func open(t *testing.T, cfg config.Database) *db.DB {
	t.Helper()
	d, err := db.Open(t.Context(), cfg)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if _, err := d.Migrate(t.Context()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return d
}

func withSchema(t *testing.T, base string) string {
	t.Helper()
	var b [6]byte
	_, _ = rand.Read(b[:])
	schema := "test_" + hex.EncodeToString(b[:])

	admin, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	if _, err := admin.ExecContext(t.Context(), "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	})

	u, err := url.Parse(base)
	if err != nil {
		t.Fatalf("parse %s: %v", DatabaseURLEnv, err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}
