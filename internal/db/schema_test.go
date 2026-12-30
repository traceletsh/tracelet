package db_test

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/traceletsh/tracelet/internal/db"
	"github.com/traceletsh/tracelet/internal/db/dbtest"
)

type foreignKey struct {
	Table, Column, References, OnDelete string
}

// Column types differ between dialects by design, so they are left out.
type schema struct {
	Columns map[string][]string
	Indexes []string
	Keys    []foreignKey
}

func describe(t *testing.T, d *db.DB) schema {
	t.Helper()
	s := schema{Columns: map[string][]string{}}
	query := func(q string, scan func(...any) error, dest ...any) {
		t.Helper()
		rows, err := d.Read.QueryContext(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			if err := rows.Scan(dest...); err != nil {
				t.Fatal(err)
			}
			if err := scan(dest...); err != nil {
				t.Fatal(err)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}
	var table, column, ref, onDelete, index string
	add := func(...any) error {
		s.Columns[table] = append(s.Columns[table], column)
		return nil
	}
	key := func(...any) error {
		s.Keys = append(s.Keys, foreignKey{table, column, ref, strings.ToUpper(onDelete)})
		return nil
	}
	if d.Dialect == db.SQLite {
		query(`SELECT m.name, p.name FROM sqlite_master m JOIN pragma_table_info(m.name) p
			WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%' AND m.name != 'goose_db_version'`, add, &table, &column)
		query(`SELECT name FROM sqlite_master WHERE type = 'index' AND sql IS NOT NULL`,
			func(...any) error { s.Indexes = append(s.Indexes, index); return nil }, &index)
		query(`SELECT m.name, f."from", f."table", f.on_delete FROM sqlite_master m JOIN pragma_foreign_key_list(m.name) f
			WHERE m.type = 'table'`, key, &table, &column, &ref, &onDelete)
	} else {
		query(`SELECT table_name, column_name FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name != 'goose_db_version'`, add, &table, &column)
		// Constraint indexes (primary keys and UNIQUE in CREATE TABLE) are implicit in SQLite.
		query(`SELECT i.indexname FROM pg_indexes i WHERE i.schemaname = current_schema()
			AND NOT EXISTS (SELECT 1 FROM pg_constraint c WHERE c.conname = i.indexname)`,
			func(...any) error { s.Indexes = append(s.Indexes, index); return nil }, &index)
		query(`SELECT t.relname, a.attname, r.relname,
			CASE c.confdeltype WHEN 'c' THEN 'CASCADE' WHEN 'n' THEN 'SET NULL' WHEN 'r' THEN 'RESTRICT' WHEN 'd' THEN 'SET DEFAULT' ELSE 'NO ACTION' END
			FROM pg_constraint c
			JOIN pg_class t ON t.oid = c.conrelid JOIN pg_class r ON r.oid = c.confrelid
			CROSS JOIN LATERAL unnest(c.conkey) AS k(attnum)
			JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.attnum
			WHERE c.contype = 'f' AND c.connamespace = current_schema()::regnamespace`, key, &table, &column, &ref, &onDelete)
	}
	for _, cols := range s.Columns {
		slices.Sort(cols)
	}
	slices.Sort(s.Indexes)
	slices.SortFunc(s.Keys, func(a, b foreignKey) int {
		return strings.Compare(a.Table+"."+a.Column, b.Table+"."+b.Column)
	})
	return s
}

func TestSchemaParity(t *testing.T) {
	url := dbtest.URL(t)
	if !strings.HasPrefix(url, "postgres") {
		t.Skip("compares SQLite with Postgres, so it runs with the Postgres suite")
	}
	pg, err := db.Open(t.Context(), dbtest.Config(url))
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()
	if _, err := pg.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	lite, err := db.Open(t.Context(), dbtest.Config("sqlite://"+filepath.Join(t.TempDir(), "parity.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer lite.Close()
	if _, err := lite.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}

	want, got := describe(t, lite), describe(t, pg)
	for table, cols := range want.Columns {
		if !slices.Equal(cols, got.Columns[table]) {
			t.Errorf("%s: SQLite has %v, Postgres %v", table, cols, got.Columns[table])
		}
	}
	for table := range got.Columns {
		if _, ok := want.Columns[table]; !ok {
			t.Errorf("table %s only exists in Postgres", table)
		}
	}
	if !slices.Equal(want.Indexes, got.Indexes) {
		t.Errorf("indexes:\nSQLite   %v\nPostgres %v", want.Indexes, got.Indexes)
	}
	if !slices.Equal(want.Keys, got.Keys) {
		t.Errorf("foreign keys:\nSQLite   %v\nPostgres %v", want.Keys, got.Keys)
	}
}

// Deleting a project or an organization relies on the database removing what belongs to it.
func TestDeletesCascade(t *testing.T) {
	s := describe(t, dbtest.Open(t))
	for _, k := range s.Keys {
		// A stored file is only deleted once no artifact uses it.
		if k.Table == "artifact_files" && k.References == "blobs" {
			continue
		}
		if k.OnDelete != "CASCADE" && k.OnDelete != "SET NULL" {
			t.Errorf("%s.%s references %s ON DELETE %s, which blocks deleting it", k.Table, k.Column, k.References, k.OnDelete)
		}
	}
	for table, cols := range s.Columns {
		if !slices.Contains(cols, "project_id") {
			continue
		}
		if !slices.Contains(s.Keys, foreignKey{table, "project_id", "projects", "CASCADE"}) {
			t.Errorf("%s.project_id does not reference projects ON DELETE CASCADE, so its rows outlive the project", table)
		}
	}
}

// Migrations already released have run on installs; changing one would leave those installs with
// a schema the code no longer expects. Add a migration instead.
func TestReleasedMigrationsAreUnchanged(t *testing.T) {
	pinned, err := os.ReadFile("testdata/released_migrations.txt")
	if err != nil {
		t.Fatal(err)
	}
	fsys := os.DirFS("migrations")
	for line := range strings.Lines(string(pinned)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		want, path, ok := strings.Cut(line, "  ")
		if !ok {
			t.Fatalf("bad line %q", line)
		}
		b, err := fs.ReadFile(fsys, path)
		if err != nil {
			t.Errorf("released migration %s: %v", path, err)
			continue
		}
		sum := sha256.Sum256(b)
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("released migration %s changed (sha256 %s)", path, got)
		}
	}
}
