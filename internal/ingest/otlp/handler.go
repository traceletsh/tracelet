// Package otlp accepts OpenTelemetry data over OTLP, both OTLP/HTTP on the paths exporters post
// to (/v1/traces, /v1/logs and /v1/metrics) and OTLP/gRPC. Exports carry a project's client key
// in the x-tracelet-key header or metadata, which exporters set with OTEL_EXPORTER_OTLP_HEADERS.
package otlp

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/traceletsh/tracelet/internal/config"
	"github.com/traceletsh/tracelet/internal/ingest"
	"github.com/traceletsh/tracelet/internal/queue"
	"github.com/traceletsh/tracelet/internal/store"
)

// KeyHeader is the request header, and gRPC metadata key, that carries the client key.
const KeyHeader = "X-Tracelet-Key"

const maxClientKeyLength = 128

type Keys interface {
	Get(ctx context.Context, publicKey string) (store.IngestKey, bool, error)
}

type RateLimiter interface {
	Allow(keyID int64, limit *store.RateLimit, n int) (ok bool, retryAfter time.Duration)
}

type Queue interface {
	Write(ctx context.Context, events []store.QueuedEvent) error
}

type Spans interface {
	Write(ctx context.Context, spans []store.Span) error
}

type Options struct {
	Keys    Keys
	Limiter RateLimiter
	// Queue takes the error events made of exceptions that spans recorded.
	Queue  Queue
	Spans  Spans
	Limits config.Ingest
	// MaxSpans bounds the spans kept of one export.
	MaxSpans int
	// Gate bounds the requests handled at once; shared with the other ingest protocols.
	Gate   *ingest.Gate
	Logger *slog.Logger
}

type Handler struct {
	Options
	now func() time.Time
}

const defaultMaxSpans = 10000

func New(o Options) *Handler {
	if o.MaxSpans <= 0 {
		o.MaxSpans = defaultMaxSpans
	}
	return &Handler{Options: o, now: time.Now}
}

// exportError is a failure exporters act on: OTLP/HTTP answers it with its status and a
// google.rpc.Status body, OTLP/gRPC with its code.
type exportError struct {
	status     int
	code       codes.Code
	message    string
	retryAfter time.Duration
}

func (e *exportError) Error() string { return e.message }

func fail(status int, code codes.Code, message string) *exportError {
	return &exportError{status: status, code: code, message: message}
}

// grpcStatus tells exporters, as OTLP/gRPC asks, how long to wait before they retry.
func (e *exportError) grpcStatus() *status.Status {
	st := status.New(e.code, e.message)
	if e.retryAfter > 0 {
		if withRetry, err := st.WithDetails(&errdetails.RetryInfo{RetryDelay: durationpb.New(e.retryAfter)}); err == nil {
			return withRetry
		}
	}
	return st
}

var errBusy = &exportError{
	status: http.StatusTooManyRequests, code: codes.ResourceExhausted, message: "Server is busy, try again later.", retryAfter: time.Second,
}

var errUnavailable = &exportError{
	status: http.StatusServiceUnavailable, code: codes.Unavailable, message: "Data could not be stored, try again later.", retryAfter: time.Second,
}

// exportErrorOf answers err, or returns nil when the exporter went away and needs no answer.
func (h *Handler) exportErrorOf(ctx context.Context, err error) *exportError {
	if e, ok := errors.AsType[*exportError](err); ok {
		return e
	}
	if ctx.Err() == nil {
		h.Logger.ErrorContext(ctx, "otlp export failed", slog.Any("error", err))
		return errUnavailable
	}
	return nil
}

func (h *Handler) authorize(ctx context.Context, publicKey string) (store.IngestKey, error) {
	if publicKey == "" {
		return store.IngestKey{}, fail(http.StatusUnauthorized, codes.Unauthenticated, "Missing client key: send it in the "+KeyHeader+" header.")
	}
	if len(publicKey) > maxClientKeyLength {
		return store.IngestKey{}, fail(http.StatusForbidden, codes.PermissionDenied, "Unknown client key.")
	}
	k, found, err := h.Keys.Get(ctx, publicKey)
	switch {
	case err != nil:
		return store.IngestKey{}, err
	case !found:
		return store.IngestKey{}, fail(http.StatusForbidden, codes.PermissionDenied, "Unknown client key.")
	case !k.Active:
		return store.IngestKey{}, fail(http.StatusForbidden, codes.PermissionDenied, "Client key is disabled.")
	}
	return k, nil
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
	}
	if err := write(ctx, h.Spans.Write, spans); err != nil {
		return nil, err
	}

	// Counted once the spans are kept, so an export retried because the server was busy does not
	// count its exceptions twice.
	events := x.errorEvents()
	var warning string
	if len(events) > 0 {
		if ok, _ := h.Limiter.Allow(key.ID, key.RateLimit, len(events)); !ok {
			warning = strconv.Itoa(len(events)) + " exceptions were not reported as errors: the client key's rate limit was reached."
			events = nil
		}
	}
	queued := make([]store.QueuedEvent, 0, len(events))
	for _, e := range events {
		payload, err := json.Marshal(e)
		if err != nil {
			return nil, err
		}
		queued = append(queued, store.QueuedEvent{
			ProjectID: key.ProjectID, Kind: store.KindEvent, EventID: e.EventID, Payload: payload, ReceivedAt: received,
		})
	}
	if err := write(ctx, h.Queue.Write, queued); err != nil {
		return nil, err
	}
	if x.rejected > 0 && warning == "" {
		warning = strconv.FormatInt(x.rejected, 10) + " spans were invalid or over the limit of one export."
	}
	if x.rejected == 0 && warning == "" {
		return nil, nil
	}
	return &coltracepb.ExportTracePartialSuccess{RejectedSpans: x.rejected, ErrorMessage: warning}, nil
}

// write hands items to a writer, telling exporters to retry later when it is busy. A retried
// export stores nothing twice: spans and events are kept once by their IDs.
func write[T any](ctx context.Context, w func(context.Context, []T) error, items []T) error {
	if len(items) == 0 {
		return nil
	}
	err := w(ctx, items)
	switch {
	case errors.Is(err, queue.ErrFull):
		return errBusy
	case errors.Is(err, queue.ErrClosed):
		return &exportError{status: http.StatusServiceUnavailable, code: codes.Unavailable, message: "Server is shutting down, try again later.", retryAfter: time.Second}
	}
	return err
}
