package store

import (
	"context"
	"time"
)

// TraceStore keeps spans. Store keeps them in the database with everything else; a store built
// for large volumes can take its place.
type TraceStore interface {
	InsertSpans(ctx context.Context, spans []Span) error
	TraceSegments(ctx context.Context, f TraceFilter) (TraceSegmentPage, error)
	TraceSpans(ctx context.Context, projectIDs []int64, traceID string, limit int) ([]StoredSpan, error)
	ApplyTraceRetention(ctx context.Context, defaultDays int) (int64, error)
}

// LogStore keeps log records, as TraceStore keeps spans.
type LogStore interface {
	InsertLogs(ctx context.Context, records []Log) error
	Logs(ctx context.Context, f LogFilter) (LogPage, error)
	HasLogs(ctx context.Context, projectIDs []int64) (bool, error)
	LogVolume(ctx context.Context, f LogFilter, bucket time.Duration) ([]LogBucket, error)
	LogPatterns(ctx context.Context, f LogFilter, limit int, bucket time.Duration) ([]LogPattern, error)
	ApplyLogRetention(ctx context.Context, defaultDays int) (int64, error)
}

var (
	_ TraceStore = (*Store)(nil)
	_ LogStore   = (*Store)(nil)
)
