package db

import (
	"context"
	"embed"
	"io/fs"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
	"github.com/pressly/goose/v3/lock"
)

// Each dialect has its own migration files with the same version numbers and the same table and
// column names; only the DDL types differ.
//
//go:embed migrations
var migrations embed.FS

func (d *DB) migrator() (*goose.Provider, error) {
	fsys, err := fs.Sub(migrations, "migrations/"+string(d.Dialect))
	if err != nil {
		return nil, err
	}
	if d.Dialect == SQLite {
		return goose.NewProvider(database.DialectSQLite3, d.Write, fsys)
	}
	// Several instances may start at once against the same Postgres; an advisory lock makes
	// exactly one of them apply migrations while the others wait.
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, err
	}
	return goose.NewProvider(database.DialectPostgres, d.Write, fsys, goose.WithSessionLocker(locker))
}

// Migrate applies all pending migrations and returns the versions it applied.
func (d *DB) Migrate(ctx context.Context) ([]int64, error) {
	p, err := d.migrator()
	if err != nil {
		return nil, err
	}
	results, err := p.Up(ctx)
	if err != nil {
		return nil, err
	}
	versions := make([]int64, 0, len(results))
	for _, r := range results {
		versions = append(versions, r.Source.Version)
	}
	return versions, nil
}

func (d *DB) HasPendingMigrations(ctx context.Context) (bool, error) {
	p, err := d.migrator()
	if err != nil {
		return false, err
	}
	return p.HasPending(ctx)
}
