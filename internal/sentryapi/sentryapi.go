// Package sentryapi serves the part of Sentry's web API that sentry-cli and the Sentry bundler
// plugins use to upload source maps and record releases. Its endpoints authenticate with
// organization tokens and answer errors as Sentry does, {"detail": "..."}, which is what those
// tools print.
package sentryapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/traceletsh/tracelet/internal/artifact"
	"github.com/traceletsh/tracelet/internal/store"
)

type Options struct {
	Store     *store.Store
	PublicURL *url.URL
	Logger    *slog.Logger
	// Artifacts takes source map uploads; MaxBundleSize is the largest it accepts.
	Artifacts     *artifact.Service
	MaxBundleSize int64
}

type API struct {
	store         *store.Store
	publicURL     *url.URL
	logger        *slog.Logger
	artifacts     *artifact.Service
	maxBundleSize int64
	now           func() time.Time
	handler       http.Handler
}

func New(o Options) *API {
	a := &API{
		store:         o.Store,
		publicURL:     o.PublicURL,
		logger:        o.Logger,
		artifacts:     o.Artifacts,
		maxBundleSize: o.MaxBundleSize,
		now:           time.Now,
	}
	mux := http.NewServeMux()
	a.routes(mux)
	a.handler = mux
	return a
}

// Register mounts the API on the server's mux. Only the prefixes Sentry's tools call are
// claimed, so these routes cannot overlap the SDK ingest paths under /api/{project_id}/.
func (a *API) Register(mux *http.ServeMux) {
	for _, prefix := range []string{"/api/0/organizations/", "/api/0/projects/"} {
		mux.Handle(prefix, a)
	}
}

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	a.handler.ServeHTTP(w, r)
}

type router interface {
	Handle(pattern string, handler http.Handler)
}

func (a *API) routes(mux router) {
	mux.Handle("GET /api/0/organizations/{org}/{$}", a.handle(a.requireToken(store.ScopeCI, a.organization)))
	mux.Handle("GET /api/0/organizations/{org}/chunk-upload/", a.handle(a.requireToken(store.ScopeCI, a.chunkUploadOptions)))
	mux.Handle("POST /api/0/organizations/{org}/chunk-upload/", a.handle(a.requireToken(store.ScopeCI, a.uploadChunks)))
	mux.Handle("POST /api/0/organizations/{org}/artifactbundle/assemble/", a.handle(a.requireToken(store.ScopeCI, a.assembleBundle)))
	a.releaseRoutes(mux)
	mux.Handle("/", a.handle(func(http.ResponseWriter, *http.Request) error { return errNotFound }))
}

// Error is a failed request. Sentry's tools only print the message.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

var errNotFound = &Error{Status: http.StatusNotFound, Message: "The requested resource does not exist"}

func badRequest(format string, args ...any) *Error {
	return &Error{Status: http.StatusBadRequest, Message: fmt.Sprintf(format, args...)}
}

type handlerFunc func(w http.ResponseWriter, r *http.Request) error

func (a *API) handle(h handlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := h(w, r)
		if err == nil {
			return
		}
		e, ok := errors.AsType[*Error](err)
		switch {
		case errors.Is(err, store.ErrNotFound), ok && e.Status == http.StatusNotFound:
			// Sentry's wording, for every miss: an organization the token cannot see included.
			e = errNotFound
		case ok:
		default:
			a.logger.ErrorContext(r.Context(), "sentry api request failed", slog.String("route", r.Pattern), slog.Any("error", err))
			e = &Error{Status: http.StatusInternalServerError, Message: "Something went wrong on the server."}
		}
		writeJSON(w, e.Status, map[string]string{"detail": e.Message})
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

const maxBodyBytes = 1 << 20

// decodeLenient reads a JSON body from another tool, which may send fields Tracelet does not
// use.
func decodeLenient(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return badRequest("The request body is not valid JSON: %v", err)
	}
	return nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
