package store

import "testing"

func SetRetentionChunk(t testing.TB, n int64) {
	old := retentionChunk
	retentionChunk = n
	t.Cleanup(func() { retentionChunk = old })
}
