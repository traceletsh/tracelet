package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/tracelet-sh/tracelet/internal/store"
)

// SummaryPreviewer sends a member last week's summary on request.
type SummaryPreviewer interface {
	Preview(ctx context.Context, orgID, userID int64) error
}

// WeeklySummary is when the weekly summary goes out, and whether it does at all: it needs SMTP.
type WeeklySummary struct {
	Enabled bool
	Day     time.Weekday
	Hour    int
}

type notificationsJSON struct {
	WeeklySummary bool `json:"weekly_summary"`
}

func (a *API) getNotifications(w http.ResponseWriter, r *http.Request, u store.User, m store.Membership) error {
	on, err := a.store.WeeklySummary(r.Context(), m.ID, u.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, notificationsJSON{WeeklySummary: on})
	return nil
}

func (a *API) updateNotifications(w http.ResponseWriter, r *http.Request, u store.User, m store.Membership) error {
	var req struct {
		WeeklySummary *bool `json:"weekly_summary"`
	}
	if err := decode(w, r, &req); err != nil {
		return err
	}
	if req.WeeklySummary != nil {
		if err := a.store.SetWeeklySummary(r.Context(), m.ID, u.ID, *req.WeeklySummary); err != nil {
			return err
		}
	}
	return a.getNotifications(w, r, u, m)
}

var errNoSummaries = &Error{Status: http.StatusConflict, Code: "email_disabled",
	Message: "Weekly summaries need email, which is not set up on this server."}

// previewSummary answers 200 whether or not the email went out, saying why when it did not, as
// the channel test does.
func (a *API) previewSummary(w http.ResponseWriter, r *http.Request, u store.User, m store.Membership) error {
	if !a.weeklySummary.Enabled || a.summaries == nil {
		return errNoSummaries
	}
	out := struct {
		OK    bool   `json:"ok"`
		Error string `json:"error,omitempty"`
	}{OK: true}
	if err := a.summaries.Preview(r.Context(), m.ID, u.ID); err != nil {
		out.OK, out.Error = false, err.Error()
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s WeeklySummary) json() map[string]any {
	return map[string]any{"enabled": s.Enabled, "day": strings.ToLower(s.Day.String()), "hour": s.Hour}
}
