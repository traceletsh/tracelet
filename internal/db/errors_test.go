package db_test

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"net"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tracelet-sh/tracelet/internal/db"
	"github.com/tracelet-sh/tracelet/internal/db/dbtest"
)

func TestIsTransient(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"nil":                  {nil, false},
		"plain":                {errors.New("bad payload"), false},
		"timeout":              {fmt.Errorf("save: %w", context.DeadlineExceeded), true},
		"bad connection":       {fmt.Errorf("save: %w", driver.ErrBadConn), true},
		"network":              {&net.OpError{Op: "dial", Err: errors.New("connection refused")}, true},
		"postgres deadlock":    {&pgconn.PgError{Code: "40P01"}, true},
		"postgres shutdown":    {&pgconn.PgError{Code: "57P01"}, true},
		"postgres disk full":   {&pgconn.PgError{Code: "53100"}, true},
		"postgres unique":      {&pgconn.PgError{Code: "23505"}, false},
		"postgres bad request": {&pgconn.PgError{Code: "42P01"}, false},
	} {
		if got := db.IsTransient(tc.err); got != tc.want {
			t.Errorf("%s: IsTransient = %v, want %v", name, got, tc.want)
		}
	}

	d := dbtest.Open(t)
	_, err := d.Write.ExecContext(t.Context(), `SELECT * FROM no_such_table`)
	if err == nil || db.IsTransient(err) {
		t.Errorf("a broken statement is not transient: %v", err)
	}
}
