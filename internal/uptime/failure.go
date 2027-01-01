package uptime

import (
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/span"
)

// Event reports a failed result as an error event, so it is grouped, alerted on and shown like
// any other. All failures of a check group into one issue.
func (c Check) Event(eventID string, r Result) *event.Event {
	e := &event.Event{
		EventID:   eventID,
		Timestamp: r.At.UTC(),
		Source:    event.SourceUptime,
		Platform:  event.PlatformOther,
		Level:     event.LevelError,
		Logger:    "tracelet.uptime",
		// The title stays the same whatever the failure, so the issue keeps its name; the
		// reason is in the uptime context and tags.
		Message:     fmt.Sprintf("%s is down", c.Name),
		Transaction: transaction(c.URL),
		Environment: c.Environment,
		Fingerprint: event.Values("tracelet.uptime", strconv.FormatInt(c.ID, 10)),
		Request:     &event.Request{URL: c.URL, Method: c.Method},
		Tags:        map[string]string{"uptime.failure": string(r.Reason)},
		Contexts:    map[string]any{"uptime": c.context(r)},
	}
	if r.StatusCode > 0 {
		e.Tags["http.status_code"] = strconv.Itoa(r.StatusCode)
	}
	e.TraceID, _ = span.TraceID(r.TraceID)
	return e
}

// CertEvent warns that the certificate of the check's URL expires soon. All warnings of a
// check group into one issue, apart from its failures.
func (c Check) CertEvent(eventID string, expires, now time.Time) *event.Event {
	host := c.URL
	if u, err := url.Parse(c.URL); err == nil {
		host = u.Hostname()
	}
	days := int(expires.Sub(now).Hours() / 24)
	return &event.Event{
		EventID:     eventID,
		Timestamp:   now.UTC(),
		Source:      event.SourceUptime,
		Platform:    event.PlatformOther,
		Level:       event.LevelWarning,
		Logger:      "tracelet.uptime",
		Message:     fmt.Sprintf("The certificate of %s expires soon", host),
		Transaction: transaction(c.URL),
		Environment: c.Environment,
		Fingerprint: event.Values("tracelet.uptime.certificate", strconv.FormatInt(c.ID, 10)),
		Tags:        map[string]string{"uptime.failure": "certificate"},
		Contexts: map[string]any{"uptime": map[string]any{
			"failure":         fmt.Sprintf("The certificate expires on %s, in %d days.", expires.UTC().Format("2006-01-02"), days),
			"url":             c.URL,
			"cert_expires_at": expires.UTC().Format(time.RFC3339),
		}},
	}
}

// transaction names the issue's culprit: the host and path checked.
func transaction(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return u.Host + u.EscapedPath()
}

func (c Check) context(r Result) map[string]any {
	ctx := map[string]any{
		"failure":         r.Detail,
		"url":             c.URL,
		"method":          c.Method,
		"expected_status": c.Statuses.String(),
		"interval":        int(c.Interval.Seconds()),
		"timeout":         int(c.Timeout.Seconds()),
		"duration_ms":     r.Duration.Milliseconds(),
	}
	if r.StatusCode > 0 {
		ctx["status_code"] = r.StatusCode
	}
	if c.BodyContains != "" {
		ctx["body_contains"] = c.BodyContains
	}
	return ctx
}
