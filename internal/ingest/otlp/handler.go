// Package otlp accepts OpenTelemetry data over OTLP, both OTLP/HTTP on the paths exporters post
// to (/v1/traces, /v1/logs and /v1/metrics) and OTLP/gRPC. Exports carry a project's client key
// in the x-tracelet-key header or metadata, which exporters set with OTEL_EXPORTER_OTLP_HEADERS.
package otlp

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"strings"
	"time"

	collogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/traceletsh/tracelet/internal/config"
	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/ingest"
	"github.com/traceletsh/tracelet/internal/logs"
	"github.com/traceletsh/tracelet/internal/scrub"
	"github.com/traceletsh/tracelet/internal/store"
)

// KeyHeader is the request header, and gRPC metadata key, that carries the client key.
const KeyHeader = "X-Tracelet-Key"

type Options struct {
	Keys    ingest.Keys
	Limiter ingest.Limiter
	// Queue takes the error events made of exceptions that spans recorded.
	Queue  ingest.Queue
	Spans  ingest.Spans
	Logs   ingest.Logs
	Limits config.Ingest
	// MaxSpans bounds the spans kept of one export.
	MaxSpans int
	// MaxLogs bounds the log records kept of one export.
	MaxLogs   int
	LogLimits logs.Limits
	// RateLimits apply to keys that do not limit their spans and logs themselves.
	RateLimits ingest.DefaultLimits
	// Gate is shared with the other ingest protocols.
	Gate   *ingest.Gate
	Logger *slog.Logger
}

type Handler struct {
	Options
	now func() time.Time
}

const (
	defaultMaxSpans = 10000
	defaultMaxLogs  = 10000
)

func New(o Options) *Handler {
	if o.MaxSpans <= 0 {
		o.MaxSpans = defaultMaxSpans
	}
	if o.MaxLogs <= 0 {
		o.MaxLogs = defaultMaxLogs
	}
	return &Handler{Options: o, now: time.Now}
}

// grpcStatus answers a refusal as OTLP/gRPC asks, telling exporters how long to wait before
// they retry.
func grpcStatus(e *ingest.Error) *status.Status {
	st := status.New(grpcCode(e.Reason), e.Message)
	if e.RetryAfter > 0 {
		if withRetry, err := st.WithDetails(&errdetails.RetryInfo{RetryDelay: durationpb.New(e.RetryAfter)}); err == nil {
			return withRetry
		}
	}
	return st
}

func grpcCode(r ingest.Reason) codes.Code {
	switch r {
	case ingest.Unauthenticated:
		return codes.Unauthenticated
	case ingest.Forbidden:
		return codes.PermissionDenied
	case ingest.NotFound:
		return codes.NotFound
	case ingest.TooLarge, ingest.Busy, ingest.RateLimited:
		return codes.ResourceExhausted
	case ingest.ShuttingDown, ingest.Unavailable:
		return codes.Unavailable
	}
	return codes.InvalidArgument
}

func (h *Handler) authorize(ctx context.Context, publicKey string) (store.IngestKey, error) {
	if publicKey == "" {
		return store.IngestKey{}, ingest.Fail(ingest.Unauthenticated, "Missing client key: send it in the "+KeyHeader+" header.")
	}
	return ingest.Authorize(ctx, h.Keys, publicKey)
}

// exportTraces keeps an export's spans and reports the exceptions they recorded as errors. It
// returns the export's partial success, or nil when all of it was kept.
func (h *Handler) exportTraces(ctx context.Context, key store.IngestKey, resourceSpans []*tracepb.ResourceSpans) (*coltracepb.ExportTracePartialSuccess, error) {
	received := h.now()
	x := readExport(resourceSpans, h.MaxSpans)
	x.mergeFailures()
	spans := make([]store.Span, len(x.spans))
	for i, sp := range x.spans {
		spans[i] = store.Span{ProjectID: key.ProjectID, ReceivedAt: received, Span: sp}
		if key.Scrub {
			scrub.Span(&spans[i].Span)
		}
	}
	var warning string
	if ok, _ := h.Limiter.Allow(key.ID, ingest.CategorySpans, h.RateLimits.For(key, ingest.CategorySpans), len(spans)); !ok {
		warning = strconv.Itoa(len(spans)) + " spans were not kept: the client key's rate limit was reached."
		x.rejected += int64(len(spans))
		spans = nil
	}
	if err := ingest.Write(ctx, h.Spans.Write, spans); err != nil {
		return nil, err
	}

	// Counted once the spans are kept, so an export retried because the server was busy does not
	// count its exceptions twice.
	limited, err := h.queueErrors(ctx, key, x.errorEvents(), received)
	if err != nil {
		return nil, err
	}
	warning = strings.TrimSpace(warning + " " + limited)
	if x.rejected > 0 && warning == "" {
		warning = strconv.FormatInt(x.rejected, 10) + " spans were invalid or over the limit of one export."
	}
	if x.rejected == 0 && warning == "" {
		return nil, nil
	}
	return &coltracepb.ExportTracePartialSuccess{RejectedSpans: x.rejected, ErrorMessage: warning}, nil
}

// exportLogs keeps an export's log records. It returns the export's partial success, or nil when
// all of it was kept.
func (h *Handler) exportLogs(ctx context.Context, key store.IngestKey, resourceLogs []*logspb.ResourceLogs) (*collogspb.ExportLogsPartialSuccess, error) {
	received := h.now()
	x := readLogs(resourceLogs, received, h.LogLimits, h.MaxLogs)
	records := make([]store.Log, len(x.records))
	for i, r := range x.records {
		if key.Scrub {
			scrub.Log(&r)
		}
		records[i] = store.Log{ProjectID: key.ProjectID, ReceivedAt: received, Record: r}
	}
	rejected := x.rejected
	var warning string
	if ok, _ := h.Limiter.Allow(key.ID, ingest.CategoryLogs, h.RateLimits.For(key, ingest.CategoryLogs), len(records)); !ok {
		warning = strconv.Itoa(len(records)) + " log records were not kept: the client key's rate limit was reached."
		rejected += int64(len(records))
		records = nil
	}
	if err := ingest.Write(ctx, h.Logs.Write, records); err != nil {
		return nil, err
	}
	limited, err := h.queueErrors(ctx, key, x.errors, received)
	if err != nil {
		return nil, err
	}
	warning = strings.TrimSpace(warning + " " + limited)
	if rejected == 0 && warning == "" {
		return nil, nil
	}
	if rejected > 0 && warning == "" {
		warning = strconv.FormatInt(rejected, 10) + " log records were over the limit of one export."
	}
	return &collogspb.ExportLogsPartialSuccess{RejectedLogRecords: rejected, ErrorMessage: warning}, nil
}

// queueErrors queues the error events of an export within the key's limit for errors. It
// returns a warning for the exporter when some were not reported.
func (h *Handler) queueErrors(ctx context.Context, key store.IngestKey, events []*event.Event, received time.Time) (string, error) {
	if len(events) == 0 {
		return "", nil
	}
	if ok, _ := h.Limiter.Allow(key.ID, ingest.CategoryErrors, key.RateLimit, len(events)); !ok {
		return strconv.Itoa(len(events)) + " exceptions were not reported as errors: the client key's rate limit was reached.", nil
	}
	queued := make([]store.QueuedEvent, 0, len(events))
	for _, e := range events {
		payload, err := json.Marshal(e)
		if err != nil {
			return "", err
		}
		queued = append(queued, store.QueuedEvent{
			ProjectID: key.ProjectID, Kind: store.KindEvent, EventID: e.EventID, Payload: payload, ReceivedAt: received,
		})
	}
	return "", ingest.Write(ctx, h.Queue.Write, queued)
}
