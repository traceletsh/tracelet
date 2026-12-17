package db

import (
	"fmt"
	"strings"
)

type target struct {
	dialect Dialect
	// SQLite: file path. Postgres: the connection URL, passed to pgx unchanged.
	dsn string
}

func parseURL(raw string) (target, error) {
	switch {
	case strings.HasPrefix(raw, "sqlite://"):
		path := strings.TrimPrefix(raw, "sqlite://")
		if path == "" {
			return target{}, fmt.Errorf("database URL %q: missing SQLite file path", raw)
		}
		if strings.ContainsAny(path, "?#") {
			return target{}, fmt.Errorf("database URL %q: SQLite path must not contain '?' or '#'", raw)
		}
		return target{dialect: SQLite, dsn: path}, nil
	case strings.HasPrefix(raw, "postgres://"), strings.HasPrefix(raw, "postgresql://"):
		return target{dialect: Postgres, dsn: raw}, nil
	default:
		return target{}, fmt.Errorf("database URL must start with sqlite:// or postgres://, got %q", redact(raw))
	}
}

func redact(raw string) string {
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return "<invalid>"
	}
	if at := strings.LastIndex(rest, "@"); at >= 0 {
		rest = "***@" + rest[at+1:]
	}
	return scheme + "://" + rest
}
