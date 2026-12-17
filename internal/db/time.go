package db

import "time"

// Timestamps are stored as BIGINT unix milliseconds in every dialect, so queries and values
// are identical across SQLite and Postgres.

func Millis(t time.Time) int64 {
	return t.UnixMilli()
}

func FromMillis(ms int64) time.Time {
	return time.UnixMilli(ms).UTC()
}
