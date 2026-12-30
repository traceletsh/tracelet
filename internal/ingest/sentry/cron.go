package sentry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/traceletsh/tracelet/internal/ingest"
	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/store"
)

// cronCheckIn takes a check-in over HTTP, as Sentry's crons API does:
//
//	curl "https://ingest.example/api/1/cron/nightly-report/<key>/?status=ok"
//
// Query parameters status, check_in_id ("latest" for the run in progress), duration in
// milliseconds, environment and release; a POST body may carry them as JSON too, along with
// monitor_config.
func (h *Handler) cronCheckIn(w http.ResponseWriter, r *http.Request, req *request) error {
	if req.key == nil {
		return ingest.Fail(ingest.Unauthenticated, "Missing client key.")
	}
	if h.Monitors == nil {
		return ingest.Fail(ingest.NotFound, "Check-ins are not accepted here.")
	}
	var raw rawCheckIn
	if r.Method == http.MethodPost {
		body, err := h.body(r)
		if err != nil {
			return err
		}
		if int64(len(body)) > h.Limits.MaxEventSize {
			return ingest.Fail(ingest.TooLarge, "Check-in is too large.")
		}
		if body = bytes.TrimSpace(body); len(body) > 0 && json.Unmarshal(body, &raw) != nil {
			return ingest.Fail(ingest.BadRequest, "Body is not a JSON object.")
		}
	}
	q := r.URL.Query()
	raw.MonitorSlug = r.PathValue("monitor_slug")
	set := func(dst *string, name string) {
		if v := q.Get(name); v != "" {
			*dst = v
		}
	}
	set(&raw.Status, "status")
	set(&raw.CheckInID, "check_in_id")
	set(&raw.Environment, "environment")
	set(&raw.Release, "release")
	if v := q.Get("duration"); v != "" {
		d, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return ingest.Fail(ingest.BadRequest, "Duration must be a number of milliseconds.")
		}
		raw.Duration = &d
	}
	latest := raw.CheckInID == "latest"
	if latest {
		raw.CheckInID = ""
	}
	c, err := raw.convert(h.now(), time.Millisecond)
	if err != nil {
		return ingest.Fail(ingest.BadRequest, "Invalid check-in: it needs a monitor slug, a status of in_progress, ok or error, and a check_in_id that is a UUID or \"latest\".")
	}
	id, err := h.recordCheckIn(r.Context(), req, c, latest)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"id": id})
	return nil
}

// recordCheckIn stores a check-in, answering the errors a job can act on.
func (h *Handler) recordCheckIn(ctx context.Context, req *request, c monitor.CheckIn, latest bool) (string, error) {
	id, err := h.Monitors.CheckIn(ctx, req.projectID, c, latest)
	switch {
	case errors.Is(err, store.ErrMonitorLimit):
		h.Logger.WarnContext(ctx, "check-in dropped: project has too many monitors",
			slog.Int64("project_id", req.projectID), slog.String("monitor", c.Slug))
		return "", ingest.Fail(ingest.Forbidden, "The project has too many monitors.")
	case errors.Is(err, store.ErrNoRun):
		return "", ingest.Fail(ingest.NotFound, "No run of this monitor is in progress.")
	case errors.Is(err, store.ErrNotFound):
		return "", ingest.Fail(ingest.NotFound, "Unknown project.")
	}
	return id, err
}
