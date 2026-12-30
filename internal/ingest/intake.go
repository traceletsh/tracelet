package ingest

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/traceletsh/tracelet/internal/queue"
	"github.com/traceletsh/tracelet/internal/store"
)

// The stores every intake hands its data to.
type (
	Keys interface {
		Get(ctx context.Context, publicKey string) (store.IngestKey, bool, error)
	}
	Limiter interface {
		Allow(keyID int64, c Category, limit *store.RateLimit, n int) (ok bool, retryAfter time.Duration)
	}
	Queue interface {
		Write(ctx context.Context, events []store.QueuedEvent) error
	}
	// Spans stores spans; it is answered once they are committed.
	Spans interface {
		Write(ctx context.Context, spans []store.Span) error
	}
	// Logs stores log records; it is answered once they are committed.
	Logs interface {
		Write(ctx context.Context, records []store.Log) error
	}
)

// DefaultLimits are the server's limits on spans and logs, for keys that do not set their own.
// Errors have none.
type DefaultLimits struct {
	Spans, Logs *store.RateLimit
}

// For is the limit on a category of the key's data: the key's own, or else the default.
func (d DefaultLimits) For(k store.IngestKey, c Category) *store.RateLimit {
	switch c {
	case CategorySpans:
		return cmp.Or(k.SpanRateLimit, d.Spans)
	case CategoryLogs:
		return cmp.Or(k.LogRateLimit, d.Logs)
	}
	return k.RateLimit
}

// Reason is why a request was refused, which each protocol answers with its own codes.
type Reason int

const (
	Unauthenticated Reason = iota + 1
	Forbidden
	NotFound
	TooLarge
	UnsupportedMedia
	BadRequest
	// Busy and RateLimited ask the client to retry later; ShuttingDown and Unavailable too.
	Busy
	RateLimited
	ShuttingDown
	Unavailable
)

// Error refuses a request.
type Error struct {
	Reason     Reason
	Message    string
	RetryAfter time.Duration
}

func (e *Error) Error() string { return e.Message }

// Status is the HTTP status that answers e.
func (e *Error) Status() int {
	switch e.Reason {
	case Unauthenticated:
		return http.StatusUnauthorized
	case Forbidden:
		return http.StatusForbidden
	case NotFound:
		return http.StatusNotFound
	case TooLarge:
		return http.StatusRequestEntityTooLarge
	case UnsupportedMedia:
		return http.StatusUnsupportedMediaType
	case Busy, RateLimited:
		return http.StatusTooManyRequests
	case ShuttingDown, Unavailable:
		return http.StatusServiceUnavailable
	}
	return http.StatusBadRequest
}

func (e *Error) RetryAfterSeconds() int64 { return Seconds(e.RetryAfter) }

// Seconds rounds up, so a client never retries before it may.
func Seconds(d time.Duration) int64 {
	return max(1, int64((d+time.Second-1)/time.Second))
}

func Fail(reason Reason, message string) *Error { return &Error{Reason: reason, Message: message} }

var (
	ErrBusy         = &Error{Reason: Busy, Message: "Server is busy, try again later.", RetryAfter: time.Second}
	errShuttingDown = &Error{Reason: ShuttingDown, Message: "Server is shutting down, try again later.", RetryAfter: time.Second}
	errUnavailable  = &Error{Reason: Unavailable, Message: "Data could not be stored, try again later.", RetryAfter: time.Second}
)

// Refusal is how err answers a client: as it is when it refuses the request, or else as the
// server failing, which is logged. It is nil when the client went away and needs no answer.
func Refusal(ctx context.Context, logger *slog.Logger, err error) *Error {
	if e, ok := errors.AsType[*Error](err); ok {
		return e
	}
	if ctx.Err() != nil {
		return nil //nolint:nilerr // the client went away; there is no one to answer
	}
	logger.ErrorContext(ctx, "ingest request failed", slog.Any("error", err))
	return errUnavailable
}

// Keys we issue are 32 hex characters; anything much longer is not worth a lookup.
const maxKeyLength = 64

// Authorize finds the active client key a request was sent with.
func Authorize(ctx context.Context, keys Keys, publicKey string) (store.IngestKey, error) {
	if publicKey == "" {
		return store.IngestKey{}, Fail(Unauthenticated, "Missing client key.")
	}
	if len(publicKey) > maxKeyLength {
		return store.IngestKey{}, Fail(Forbidden, "Unknown client key.")
	}
	k, found, err := keys.Get(ctx, publicKey)
	switch {
	case err != nil:
		return store.IngestKey{}, err
	case !found:
		return store.IngestKey{}, Fail(Forbidden, "Unknown client key.")
	case !k.Active:
		return store.IngestKey{}, Fail(Forbidden, "Client key is disabled.")
	}
	return k, nil
}

// Body reads the request body within the size limits.
func Body(r *http.Request, maxCompressed, maxDecompressed int64) ([]byte, error) {
	b, err := ReadBody(r, maxCompressed, maxDecompressed)
	switch {
	case errors.Is(err, ErrTooLarge):
		return nil, Fail(TooLarge, "Request body is too large.")
	case errors.Is(err, ErrUnsupportedEncoding):
		return nil, Fail(UnsupportedMedia, "Unsupported Content-Encoding.")
	case err != nil:
		return nil, Fail(BadRequest, "Request body could not be read.")
	}
	return b, nil
}

// Write hands items to a writer, asking the client to retry later when it is busy. A retried
// request stores nothing twice: what intakes write is kept once by its ID.
func Write[T any](ctx context.Context, w func(context.Context, []T) error, items []T) error {
	if len(items) == 0 {
		return nil
	}
	err := w(ctx, items)
	switch {
	case errors.Is(err, queue.ErrFull):
		return ErrBusy
	case errors.Is(err, queue.ErrClosed):
		return errShuttingDown
	}
	return err
}
