package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"

	"github.com/traceletsh/tracelet/internal/config"
)

// DB holds separate pools for writes and reads. SQLite allows a single writer at a time, so its
// write pool has exactly one connection (avoiding SQLITE_BUSY between our own writers) while reads
// use a separate read-only pool that WAL mode lets run concurrently. For Postgres both are the
// same pool.
type DB struct {
	Dialect Dialect
	Write   *sql.DB
	Read    *sql.DB
}

func Open(ctx context.Context, cfg config.Database) (*DB, error) {
	t, err := parseURL(cfg.URL)
	if err != nil {
		return nil, err
	}
	var d *DB
	switch t.dialect {
	case SQLite:
		d, err = openSQLite(t.dsn, cfg)
	case Postgres:
		d, err = openPostgres(t.dsn, cfg)
	}
	if err != nil {
		return nil, err
	}
	pingCtx, cancel := context.WithTimeout(ctx, cfg.ConnectTimeout)
	defer cancel()
	if err := d.ping(pingCtx); err != nil {
		_ = d.Close()
		return nil, err
	}
	return d, nil
}

func (d *DB) Rebind(query string) string { return d.Dialect.Rebind(query) }

func (d *DB) Close() error {
	if d.Read == d.Write {
		return d.Write.Close()
	}
	return errors.Join(d.Write.Close(), d.Read.Close())
}

func (d *DB) ping(ctx context.Context) error {
	if err := d.Write.PingContext(ctx); err != nil {
		return fmt.Errorf("connect to %s database: %w", d.Dialect, err)
	}
	if err := d.Read.PingContext(ctx); err != nil {
		return fmt.Errorf("connect to %s database: %w", d.Dialect, err)
	}
	return nil
}

func openSQLite(path string, cfg config.Database) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}

	params := url.Values{}
	params.Add("_pragma", "busy_timeout("+strconv.FormatInt(cfg.BusyTimeout.Milliseconds(), 10)+")")
	params.Add("_pragma", "journal_mode(WAL)")
	params.Add("_pragma", "synchronous(NORMAL)")
	params.Add("_pragma", "foreign_keys(ON)")

	// BEGIN IMMEDIATE takes the write lock up front instead of failing on upgrade mid-transaction.
	writeParams := cloneValues(params)
	writeParams.Set("_txlock", "immediate")
	write, err := sql.Open("sqlite", "file:"+path+"?"+writeParams.Encode())
	if err != nil {
		return nil, err
	}
	write.SetMaxOpenConns(1)
	write.SetConnMaxLifetime(cfg.ConnMaxLifetime)

	readParams := cloneValues(params)
	readParams.Add("_pragma", "query_only(ON)")
	read, err := sql.Open("sqlite", "file:"+path+"?"+readParams.Encode())
	if err != nil {
		_ = write.Close()
		return nil, err
	}
	read.SetMaxOpenConns(cfg.MaxOpenConns)
	read.SetMaxIdleConns(cfg.MaxOpenConns)
	read.SetConnMaxLifetime(cfg.ConnMaxLifetime)

	return &DB{Dialect: SQLite, Write: write, Read: read}, nil
}

func openPostgres(dsn string, cfg config.Database) (*DB, error) {
	pool, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(cfg.MaxOpenConns)
	pool.SetMaxIdleConns(cfg.MaxOpenConns)
	pool.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	return &DB{Dialect: Postgres, Write: pool, Read: pool}, nil
}

func cloneValues(v url.Values) url.Values {
	out := make(url.Values, len(v))
	for k, vs := range v {
		out[k] = append([]string(nil), vs...)
	}
	return out
}
