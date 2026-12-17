package db_test

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/db"
	"github.com/tracelet-sh/tracelet/internal/db/dbtest"
)

func TestMigrationsApplyAndAreIdempotent(t *testing.T) {
	d := dbtest.Open(t)
	applied, err := d.Migrate(t.Context())
	if err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	if len(applied) != 0 {
		t.Fatalf("second Migrate applied %v, want nothing", applied)
	}
	pending, err := d.HasPendingMigrations(t.Context())
	if err != nil || pending {
		t.Fatalf("HasPendingMigrations = %v, %v", pending, err)
	}
}

func TestPortableQueries(t *testing.T) {
	d := dbtest.Open(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	upsert := d.Rebind(`INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`)

	if _, err := d.Write.ExecContext(ctx, upsert, "theme", "light", db.Millis(now)); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if _, err := d.Write.ExecContext(ctx, upsert, "theme", "dark", db.Millis(now.Add(time.Hour))); err != nil {
		t.Fatalf("upsert: %v", err)
	}

	var value string
	var updated int64
	err := d.Read.QueryRowContext(ctx, d.Rebind(`SELECT value, updated_at FROM settings WHERE key = ?`), "theme").
		Scan(&value, &updated)
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	if value != "dark" || !db.FromMillis(updated).Equal(now.Add(time.Hour)) {
		t.Fatalf("got %q at %v", value, db.FromMillis(updated))
	}
}

func TestConcurrentMigrationsOnPostgres(t *testing.T) {
	url := dbtest.URL(t)
	if !strings.HasPrefix(url, "postgres") {
		t.Skip("multiple instances migrating at once only happens with Postgres")
	}

	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() {
			d, err := db.Open(t.Context(), dbtest.Config(url))
			if err != nil {
				errs[i] = err
				return
			}
			defer d.Close()
			_, errs[i] = d.Migrate(t.Context())
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatalf("concurrent migrations: %v", err)
	}
}

func TestOpenRespectsConnectTimeout(t *testing.T) {
	cfg := dbtest.Config("postgres://u:p@10.255.255.1:5432/x?sslmode=disable")
	cfg.ConnectTimeout = 200 * time.Millisecond

	start := time.Now()
	_, err := db.Open(t.Context(), cfg)
	if err == nil {
		t.Fatal("expected error for unreachable host")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("Open took %v, want it bounded by the connect timeout", elapsed)
	}
}

func TestSQLiteReadPoolIsReadOnly(t *testing.T) {
	d, err := db.Open(t.Context(), dbtest.Config("sqlite://"+filepath.Join(t.TempDir(), "ro.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}

	_, err = d.Read.ExecContext(t.Context(), `INSERT INTO settings (key, value, updated_at) VALUES ('a', 'b', 0)`)
	if err == nil || !strings.Contains(err.Error(), "readonly") {
		t.Fatalf("write through read pool: err = %v, want readonly error", err)
	}
}

func TestSQLitePragmas(t *testing.T) {
	d, err := db.Open(t.Context(), dbtest.Config("sqlite://"+filepath.Join(t.TempDir(), "nested", "p.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	var journal string
	var fk int
	if err := d.Write.QueryRowContext(t.Context(), "PRAGMA journal_mode").Scan(&journal); err != nil {
		t.Fatal(err)
	}
	if err := d.Write.QueryRowContext(t.Context(), "PRAGMA foreign_keys").Scan(&fk); err != nil {
		t.Fatal(err)
	}
	if journal != "wal" || fk != 1 {
		t.Fatalf("journal_mode = %q, foreign_keys = %d", journal, fk)
	}
}

func TestSQLiteConcurrentWritesDoNotFail(t *testing.T) {
	d, err := db.Open(t.Context(), dbtest.Config("sqlite://"+filepath.Join(t.TempDir(), "c.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make([]error, 50)
	for i := range errs {
		wg.Go(func() {
			_, errs[i] = d.Write.ExecContext(t.Context(),
				`INSERT INTO settings (key, value, updated_at) VALUES (?, 'v', 0)`, fmt.Sprintf("k%d", i))
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatalf("concurrent writes: %v", err)
	}
}
