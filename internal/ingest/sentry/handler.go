// Package sentry accepts events from Sentry SDKs on the routes they send to:
// /api/{project_id}/envelope/ and the older /api/{project_id}/store/.
package sentry

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/traceletsh/tracelet/internal/config"
	"github.com/traceletsh/tracelet/internal/health"
	"github.com/traceletsh/tracelet/internal/ingest"
	"github.com/traceletsh/tracelet/internal/logs"
	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/scrub"
	"github.com/traceletsh/tracelet/internal/store"
)

// Monitors records cron check-ins and returns the run's ID.
type Monitors interface {
	CheckIn(ctx context.Context, projectID int64, c monitor.CheckIn, latest bool) (string, error)
}

// Health counts how sessions and requests ended.
type Health interface {
	RecordHealth(ctx context.Context, projectID int64, reports []health.Report) error
}

const defaultMaxSpans = 1000

type Options struct {
	Keys    ingest.Keys
	Limiter ingest.Limiter
	Queue   ingest.Queue
	// Spans takes the spans of transactions and span items; without it they are dropped.
	Spans  ingest.Spans
	Limits config.Ingest
	// MaxSpans bounds the spans kept of one transaction or span item.
	MaxSpans int
	// Monitors takes check_in items and HTTP check-ins; without it they are dropped.
	Monitors Monitors
	// Health takes session and sessions items; without it they are dropped.
	Health Health
	// Logs takes log items; without it they are dropped.
	Logs      ingest.Logs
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

func New(o Options) *Handler {
	if o.MaxSpans <= 0 {
		o.MaxSpans = defaultMaxSpans
	}
	return &Handler{Options: o, now: time.Now}
}

// Register adds the ingest routes to mux. They live outside the UI's API: SDKs post from other
// origins without cookies and authenticate with the client key instead.
func (h *Handler) Register(mux *http.ServeMux) {
	for _, route := range []struct {
		path   string
		handle func(http.ResponseWriter, *http.Request, *request) error
	}{
		{"/api/{project_id}/envelope", h.envelope},
		{"/api/{project_id}/store", h.store},
	} {
		post := h.serve(route.handle)
		// SDKs use the trailing slash; accept the bare path too.
		for _, path := range []string{route.path, route.path + "/{$}"} {
			mux.Handle("POST "+path, post)
			mux.HandleFunc("OPTIONS "+path, preflight)
		}
	}
	// HTTP check-ins, for jobs without an SDK: the key may be in the path, as Sentry's are.
	cron := h.serve(h.cronCheckIn)
	for _, path := range []string{"/api/{project_id}/cron/{monitor_slug}", "/api/{project_id}/cron/{monitor_slug}/{sentry_key}"} {
		for _, p := range []string{path, path + "/{$}"} {
			mux.Handle("GET "+p, cron)
			mux.Handle("POST "+p, cron)
			mux.HandleFunc("OPTIONS "+p, preflight)
		}
	}
}

func setCORS(h http.Header) {
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Expose-Headers", "X-Sentry-Error, X-Sentry-Rate-Limits, Retry-After")
}

func preflight(w http.ResponseWriter, _ *http.Request) {
	h := w.Header()
	setCORS(h)
	h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	h.Set("Access-Control-Allow-Headers",
		"Content-Type, Content-Encoding, Authorization, X-Sentry-Auth, sentry-trace, baggage")
	h.Set("Access-Control-Max-Age", "3600")
	w.WriteHeader(http.StatusNoContent)
}

// limitedError is a refusal that tells SDKs, in X-Sentry-Rate-Limits, which kinds of data to
// hold back.
type limitedError struct {
	err        *ingest.Error
	rateLimits string
}

func (e *limitedError) Error() string { return e.err.Message }
func (e *limitedError) Unwrap() error { return e.err }

// maxEnvelopeEvents bounds the events of one envelope. SDKs send one; a flood of tiny ones in a
// single request would otherwise cost no more than a single request to send.
const maxEnvelopeEvents = 100

type request struct {
	projectID int64
	// key is the authenticated client key, or nil while the key can only come from the body.
	key *store.IngestKey
}

func (h *Handler) serve(handle func(http.ResponseWriter, *http.Request, *request) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setCORS(w.Header())
		var err error = ingest.ErrBusy
		if release, ok := h.Gate.Enter(r.Context()); ok {
			err = h.dispatch(w, r, handle)
			release()
		}
		if err == nil {
			return
		}
		e := ingest.Refusal(r.Context(), h.Logger, err)
		if e == nil {
			return
		}
		// Answered as Relay does: the reason in a "detail" field and the X-Sentry-Error header,
		// which SDKs log.
		hdr := w.Header()
		hdr.Set("X-Sentry-Error", e.Message)
		if e.RetryAfter > 0 {
			hdr.Set("Retry-After", strconv.FormatInt(e.RetryAfterSeconds(), 10))
		}
		if le, ok := errors.AsType[*limitedError](err); ok {
			hdr.Set("X-Sentry-Rate-Limits", le.rateLimits)
		}
		writeJSON(w, e.Status(), map[string]string{"detail": e.Message})
	})
}

func (h *Handler) dispatch(w http.ResponseWriter, r *http.Request, handle func(http.ResponseWriter, *http.Request, *request) error) error {
	projectID, err := strconv.ParseInt(r.PathValue("project_id"), 10, 64)
	if err != nil || projectID < 1 {
		return ingest.Fail(ingest.NotFound, "Unknown project.")
	}
	req := &request{projectID: projectID}
	// Check the key before reading the body when the request carries it, so invalid keys cost
	// no more than a header parse.
	pk := requestKey(r)
	if pk == "" {
		pk = r.PathValue("sentry_key")
	}
	if pk != "" {
		if err := h.authenticate(r.Context(), req, pk); err != nil {
			return err
		}
	}
	return handle(w, r, req)
}

func (h *Handler) authenticate(ctx context.Context, req *request, publicKey string) error {
	k, err := ingest.Authorize(ctx, h.Keys, publicKey)
	if err != nil {
		return err
	}
	if k.ProjectID != req.projectID {
		return ingest.Fail(ingest.Forbidden, "Client key does not belong to this project.")
	}
	req.key = &k
	return nil
}

func (h *Handler) body(r *http.Request) ([]byte, error) {
	return ingest.Body(r, h.Limits.MaxCompressedSize, h.Limits.MaxDecompressedSize)
}

func (h *Handler) envelope(w http.ResponseWriter, r *http.Request, req *request) error {
	body, err := h.body(r)
	if err != nil {
		return err
	}
	env, err := ParseEnvelope(body)
	if err != nil {
		var me *MalformedError
		_ = errors.As(err, &me)
		return ingest.Fail(ingest.BadRequest, "Invalid envelope: "+me.Reason+".")
	}
	if req.key == nil {
		pk := dsnKey(env.Header.DSN)
		if pk == "" {
			return ingest.Fail(ingest.Unauthenticated, "Missing client key.")
		}
		if err := h.authenticate(r.Context(), req, pk); err != nil {
			return err
		}
	}

	headerID, _ := normalizeEventID(env.Header.EventID)
	received := h.now()
	var (
		events   []store.QueuedEvent
		spans    []store.Span
		checkIns []monitor.CheckIn
		reports  []health.Report
		records  []store.Log
	)
	// Errors, messages, spans, logs, check-ins and sessions are kept; the SDK is told every other item was accepted so
	// that it does not retry or warn.
	for _, item := range env.Items {
		switch item.Type {
		case "event":
			if len(events) == maxEnvelopeEvents {
				return ingest.Fail(ingest.TooLarge, "Envelope has too many events.")
			}
			e, err := h.event(req, item.Payload, headerID, received)
			if err != nil {
				return err
			}
			events = append(events, e)
		case "check_in":
			if h.Monitors == nil {
				continue
			}
			if int64(len(item.Payload)) > h.Limits.MaxEventSize {
				return ingest.Fail(ingest.TooLarge, "Check-in is too large.")
			}
			// A check-in that cannot be read is dropped, so it never costs the errors sent with it.
			if c, err := checkIn(item.Payload, received, time.Second); err == nil {
				checkIns = append(checkIns, c)
			}
		case "session", "sessions":
			if h.Health == nil || int64(len(item.Payload)) > h.Limits.MaxEventSize {
				continue
			}
			if item.Type == "sessions" {
				reports = append(reports, sessionAggregates(req.projectID, item.Payload)...)
			} else if r, ok := session(req.projectID, item.Payload); ok {
				reports = append(reports, r)
			}
		case "log":
			// An oversized batch of logs is dropped, so it never costs the errors sent with it.
			if h.Logs == nil || int64(len(item.Payload)) > h.Limits.MaxEventSize {
				continue
			}
			for _, l := range logItems(item.Payload, received, h.LogLimits) {
				records = append(records, store.Log{ProjectID: req.projectID, ReceivedAt: received, Record: l})
			}
		case "transaction", "span":
			if h.Spans == nil {
				continue
			}
			if int64(len(item.Payload)) > h.Limits.MaxEventSize {
				return ingest.Fail(ingest.TooLarge, "Event is too large.")
			}
			read := spanItems
			if item.Type == "transaction" {
				read = transaction
			}
			for _, s := range read(item.Payload, h.MaxSpans) {
				spans = append(spans, store.Span{ProjectID: req.projectID, ReceivedAt: received, Span: s})
			}
		}
	}
	if err := h.enqueue(r.Context(), req, events); err != nil {
		return err
	}
	// Spans and logs over the key's limits are dropped, and the SDK told to hold them back, while
	// the rest of the envelope is kept.
	var limited []string
	spans = allow(h, req.key, ingest.CategorySpans, spans, "transaction;span", &limited)
	records = allow(h, req.key, ingest.CategoryLogs, records, "log_item", &limited)
	if len(limited) > 0 {
		w.Header().Set("X-Sentry-Rate-Limits", strings.Join(limited, ","))
	}
	if req.key.Scrub {
		for i := range spans {
			scrub.Span(&spans[i].Span)
		}
		for i := range records {
			scrub.Log(&records[i].Record)
		}
	}
	if err := h.writeTelemetry(r.Context(), spans, records); err != nil {
		return err
	}
	if len(reports) > 0 {
		if err := h.Health.RecordHealth(r.Context(), req.projectID, reports); err != nil {
			return err
		}
	}
	for _, c := range checkIns {
		if _, err := h.recordCheckIn(r.Context(), req, c, false); err != nil {
			// A check-in that is refused does not fail the envelope it came in.
			if _, refused := errors.AsType[*ingest.Error](err); !refused {
				return err
			}
		}
	}

	id := headerID
	if len(events) > 0 {
		id = events[0].EventID
	}
	if id == "" {
		writeJSON(w, http.StatusOK, struct{}{})
		return nil
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id})
	return nil
}

func (h *Handler) store(w http.ResponseWriter, r *http.Request, req *request) error {
	if req.key == nil {
		return ingest.Fail(ingest.Unauthenticated, "Missing client key.")
	}
	body, err := h.body(r)
	if err != nil {
		return err
	}
	e, err := h.event(req, body, "", h.now())
	if err != nil {
		return err
	}
	if err := h.enqueue(r.Context(), req, []store.QueuedEvent{e}); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": e.EventID})
	return nil
}

// event checks an event payload and gives it an ID if the SDK did not: the payload's event_id,
// else the envelope's, else a new one.
func (h *Handler) event(req *request, payload []byte, fallbackID string, received time.Time) (store.QueuedEvent, error) {
	if int64(len(payload)) > h.Limits.MaxEventSize {
		return store.QueuedEvent{}, ingest.Fail(ingest.TooLarge, "Event is too large.")
	}
	payload = bytes.TrimSpace(payload)
	if !isObject(payload) {
		return store.QueuedEvent{}, ingest.Fail(ingest.BadRequest, "Event is not a JSON object.")
	}
	var fields struct {
		EventID string `json:"event_id"`
	}
	_ = json.Unmarshal(payload, &fields)
	id, ok := normalizeEventID(fields.EventID)
	if !ok {
		id = fallbackID
	}
	if id == "" {
		id = newEventID()
	}
	return store.QueuedEvent{
		ProjectID:  req.projectID,
		Kind:       store.KindSentryEvent,
		EventID:    id,
		Payload:    payload,
		ReceivedAt: received,
	}, nil
}

func (h *Handler) enqueue(ctx context.Context, req *request, events []store.QueuedEvent) error {
	if len(events) == 0 {
		return nil
	}
	if ok, wait := h.Limiter.Allow(req.key.ID, ingest.CategoryErrors, req.key.RateLimit, len(events)); !ok {
		e := &ingest.Error{Reason: ingest.RateLimited, Message: "Client key rate limit reached.", RetryAfter: wait}
		// Only errors are limited; the SDK keeps sending other kinds of data.
		return &limitedError{err: e, rateLimits: strconv.FormatInt(e.RetryAfterSeconds(), 10) + ":error:key"}
	}
	return ingest.Write(ctx, h.Queue.Write, events)
}

// allow keeps items if the key's limit for their category lets them through, and otherwise adds
// the categories to hold back, in X-Sentry-Rate-Limits form, to limited.
func allow[T any](h *Handler, key *store.IngestKey, c ingest.Category, items []T, categories string, limited *[]string) []T {
	ok, wait := h.Limiter.Allow(key.ID, c, h.RateLimits.For(*key, c), len(items))
	if ok {
		return items
	}
	*limited = append(*limited, strconv.FormatInt(ingest.Seconds(wait), 10)+":"+categories+":key")
	return nil
}

// writeTelemetry stores spans and logs. They may only hold some of the server's ingest slots,
// so that a flood of them never keeps errors out.
func (h *Handler) writeTelemetry(ctx context.Context, spans []store.Span, records []store.Log) error {
	if len(spans) == 0 && len(records) == 0 {
		return nil
	}
	release, ok := h.Gate.TryTelemetry()
	if !ok {
		return holdBack(ingest.ErrBusy, "transaction;span;log_item")
	}
	defer release()
	if err := h.writeSpans(ctx, spans); err != nil {
		return err
	}
	return h.writeLogs(ctx, records)
}

// holdBack tells SDKs that are refused for being too busy to hold back the given categories of
// data and keep sending the rest.
func holdBack(err error, categories string) error {
	if e, ok := errors.AsType[*ingest.Error](err); ok && e.Reason == ingest.Busy {
		return &limitedError{err: e, rateLimits: strconv.FormatInt(e.RetryAfterSeconds(), 10) + ":" + categories + ":organization"}
	}
	return err
}

// writeSpans stores spans; when the server is busy, SDKs are told to hold back spans and keep
// sending errors.
func (h *Handler) writeSpans(ctx context.Context, spans []store.Span) error {
	if len(spans) == 0 {
		return nil
	}
	return holdBack(ingest.Write(ctx, h.Spans.Write, spans), "transaction;span")
}

// writeLogs stores log records; when the server is busy, SDKs are told to hold back logs and
// keep sending errors.
func (h *Handler) writeLogs(ctx context.Context, records []store.Log) error {
	if len(records) == 0 {
		return nil
	}
	return holdBack(ingest.Write(ctx, h.Logs.Write, records), "log_item")
}

// normalizeEventID accepts the 32 hex digits SDKs send, with or without UUID dashes.
func normalizeEventID(s string) (string, bool) {
	s = strings.ToLower(strings.ReplaceAll(s, "-", ""))
	if len(s) != 32 {
		return "", false
	}
	if _, err := hex.DecodeString(s); err != nil {
		return "", false
	}
	return s, true
}

func newEventID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
