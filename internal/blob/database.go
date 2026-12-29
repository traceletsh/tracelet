package blob

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/tracelet-sh/tracelet/internal/db"
)

// deleteBatch keeps the number of parameters of one statement well under SQLite's limit.
const deleteBatch = 500

// Database keeps bytes in the blob_data table, so a backup of the database holds them too.
type Database struct {
	db *db.DB
}

func NewDatabase(d *db.DB) *Database { return &Database{db: d} }

func (s *Database) Put(ctx context.Context, key string, data []byte) error {
	_, err := s.db.Write.ExecContext(ctx, s.db.Rebind(`
		INSERT INTO blob_data (key, data) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET data = excluded.data`), key, data)
	return err
}

func (s *Database) Get(ctx context.Context, key string) ([]byte, error) {
	var data []byte
	err := s.db.Read.QueryRowContext(ctx, s.db.Rebind(`SELECT data FROM blob_data WHERE key = ?`), key).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return data, err
}

func (s *Database) Delete(ctx context.Context, keys ...string) error {
	for len(keys) > 0 {
		n := min(len(keys), deleteBatch)
		args := make([]any, n)
		for i, k := range keys[:n] {
			args[i] = k
		}
		query := `DELETE FROM blob_data WHERE key IN (?` + strings.Repeat(", ?", n-1) + `)`
		if _, err := s.db.Write.ExecContext(ctx, s.db.Rebind(query), args...); err != nil {
			return err
		}
		keys = keys[n:]
	}
	return nil
}

func (s *Database) Check(ctx context.Context) error {
	var n int
	return s.db.Read.QueryRowContext(ctx, `SELECT count(*) FROM blob_data WHERE 1 = 0`).Scan(&n)
}
