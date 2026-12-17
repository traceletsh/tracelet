package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/tracelet-sh/tracelet/internal/store"
)

// Error is the body of every failed response: {"error": {"code", "message", "fields"}}.
// Code is stable for programs; Message is for people; Fields maps input names to problems.
type Error struct {
	Status     int               `json:"-"`
	Code       string            `json:"code"`
	Message    string            `json:"message"`
	Fields     map[string]string `json:"fields,omitempty"`
	RetryAfter time.Duration     `json:"-"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

var (
	errNotFound     = &Error{Status: http.StatusNotFound, Code: "not_found", Message: "Not found."}
	errUnauthorized = &Error{Status: http.StatusUnauthorized, Code: "unauthorized", Message: "Please log in."}
	errForbidden    = &Error{Status: http.StatusForbidden, Code: "forbidden", Message: "You don't have permission to do that."}
)

func invalid(fields map[string]string) *Error {
	return &Error{Status: http.StatusBadRequest, Code: "invalid", Message: "Please correct the highlighted fields.", Fields: fields}
}

type handlerFunc func(w http.ResponseWriter, r *http.Request) error

func (a *API) handle(h handlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			a.writeErr(w, r, err)
		}
	})
}

func (a *API) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	if apiErr, ok := errors.AsType[*Error](err); ok {
		writeError(w, apiErr)
		return
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, errNotFound)
	case errors.Is(err, store.ErrConflict):
		writeError(w, &Error{Status: http.StatusConflict, Code: "conflict", Message: "This conflicts with a change made at the same time. Please try again."})
	default:
		a.logger.ErrorContext(r.Context(), "api request failed", slog.String("route", r.Pattern), slog.Any("error", err))
		writeError(w, &Error{Status: http.StatusInternalServerError, Code: "internal", Message: "Something went wrong."})
	}
}

func writeError(w http.ResponseWriter, e *Error) {
	if e.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(e.RetryAfter.Seconds())+1))
	}
	writeJSON(w, e.Status, map[string]*Error{"error": e})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

const maxBodyBytes = 1 << 20

func decode(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return &Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "Request body is not valid JSON: " + err.Error()}
	}
	return nil
}
