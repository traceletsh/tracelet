package api

import (
	"encoding/json"
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/store"
)

type userJSON struct {
	ID          int64  `json:"id"`
	Email       string `json:"email"`
	Name        string `json:"name"`
	IsSuperuser bool   `json:"is_superuser"`
}

func toUser(u store.User) userJSON {
	return userJSON{ID: u.ID, Email: u.Email, Name: u.Name, IsSuperuser: u.IsSuperuser}
}

type organizationJSON struct {
	ID             int64      `json:"id"`
	Slug           string     `json:"slug"`
	Name           string     `json:"name"`
	Role           store.Role `json:"role"`
	OnboardingDone bool       `json:"onboarding_done"`
	// RetentionDays, TraceRetentionDays and LogRetentionDays are how many days events, spans and
	// logs are kept; null uses the server's default.
	RetentionDays      *int `json:"retention_days"`
	TraceRetentionDays *int `json:"trace_retention_days"`
	LogRetentionDays   *int `json:"log_retention_days"`
}

func toOrganization(m store.Membership) organizationJSON {
	return organizationJSON{
		ID:                 m.ID,
		Slug:               m.Slug,
		Name:               m.Name,
		Role:               m.Role,
		OnboardingDone:     m.OnboardingCompletedAt != nil,
		RetentionDays:      m.RetentionDays,
		TraceRetentionDays: m.TraceRetentionDays,
		LogRetentionDays:   m.LogRetentionDays,
	}
}

type meJSON struct {
	User          userJSON           `json:"user"`
	Organizations []organizationJSON `json:"organizations"`
}

type memberJSON struct {
	UserID   int64      `json:"user_id"`
	Email    string     `json:"email"`
	Name     string     `json:"name"`
	Role     store.Role `json:"role"`
	JoinedAt time.Time  `json:"joined_at"`
}

func toMember(m store.Member) memberJSON {
	return memberJSON{UserID: m.UserID, Email: m.Email, Name: m.Name, Role: m.Role, JoinedAt: m.JoinedAt}
}

type inviteJSON struct {
	ID            int64      `json:"id"`
	Email         string     `json:"email"`
	Role          store.Role `json:"role"`
	InvitedByName string     `json:"invited_by_name"`
	CreatedAt     time.Time  `json:"created_at"`
	ExpiresAt     time.Time  `json:"expires_at"`
	Expired       bool       `json:"expired"`
}

func toInvite(inv store.Invite, now time.Time) inviteJSON {
	return inviteJSON{
		ID:            inv.ID,
		Email:         inv.Email,
		Role:          inv.Role,
		InvitedByName: inv.InvitedByName,
		CreatedAt:     inv.CreatedAt,
		ExpiresAt:     inv.ExpiresAt,
		Expired:       !now.Before(inv.ExpiresAt),
	}
}

const (
	maxNameLength = 100
	// maxShortNameLength is for names shown in tight places like the sidebar and breadcrumbs:
	// organizations, projects and client keys.
	maxShortNameLength = 32
	maxEmailLength     = 254
)

// fieldErrors collects validation problems per input so forms can show them next to fields.
type fieldErrors map[string]string

func (f fieldErrors) err() error {
	if len(f) == 0 {
		return nil
	}
	return invalid(f)
}

func (f fieldErrors) name(field, value string) string {
	return f.text(field, value, maxNameLength)
}

// text checks a required single-line value of at most max characters.
func (f fieldErrors) text(field, value string, max int) string {
	value = strings.TrimSpace(value)
	switch n := utf8.RuneCountInString(value); {
	case n == 0:
		f[field] = "Required."
	case n > max:
		f[field] = fmt.Sprintf("Must be at most %d characters.", max)
	}
	return value
}

func (f fieldErrors) email(field, value string) string {
	value = store.NormalizeEmail(value)
	addr, err := mail.ParseAddress(value)
	switch {
	case value == "":
		f[field] = "Required."
	case err != nil || addr.Address != value || len(value) > maxEmailLength:
		f[field] = "Enter a valid email address."
	}
	return value
}

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func (f fieldErrors) slug(field, value string) string {
	value = strings.TrimSpace(value)
	switch {
	case value == "":
		f[field] = "Required."
	case len(value) > store.MaxSlugLength:
		f[field] = fmt.Sprintf("Must be at most %d characters.", store.MaxSlugLength)
	case !slugPattern.MatchString(value):
		f[field] = "Use lowercase letters, numbers and single dashes, not at the start or end."
	case strings.Trim(value, "0123456789") == "":
		f[field] = "Must contain a letter."
	}
	return value
}

func (f fieldErrors) role(field string, value store.Role) {
	if !value.Valid() {
		f[field] = "Must be owner, admin or member."
	}
}

type projectJSON struct {
	ID             int64      `json:"id"`
	Slug           string     `json:"slug"`
	Name           string     `json:"name"`
	Platform       string     `json:"platform"`
	ScrubData      bool       `json:"scrub_data"`
	CreatedAt      time.Time  `json:"created_at"`
	ReceivedEvents int64      `json:"received_events"`
	FirstEventAt   *time.Time `json:"first_event_at"`
	LastEventAt    *time.Time `json:"last_event_at"`
}

func toProject(p store.Project) projectJSON {
	return projectJSON{
		ID:             p.ID,
		Slug:           p.Slug,
		Name:           p.Name,
		Platform:       p.Platform,
		ScrubData:      p.ScrubData,
		CreatedAt:      p.CreatedAt,
		ReceivedEvents: p.ReceivedEvents,
		FirstEventAt:   p.FirstEventAt,
		LastEventAt:    p.LastEventAt,
	}
}

type projectKeyJSON struct {
	ID        int64          `json:"id"`
	Label     string         `json:"label"`
	PublicKey string         `json:"public_key"`
	DSN       string         `json:"dsn"`
	Active    bool           `json:"is_active"`
	RateLimit *rateLimitJSON `json:"rate_limit"`
	// SpanRateLimit and LogRateLimit are the key's own; null means the server's default.
	SpanRateLimit *rateLimitJSON `json:"span_rate_limit"`
	LogRateLimit  *rateLimitJSON `json:"log_rate_limit"`
	CreatedAt     time.Time      `json:"created_at"`
}

type rateLimitJSON struct {
	Count         int `json:"count"`
	WindowSeconds int `json:"window_seconds"`
}

func toRateLimit(r *store.RateLimit) *rateLimitJSON {
	if r == nil {
		return nil
	}
	return &rateLimitJSON{Count: r.Count, WindowSeconds: int(r.Window / time.Second)}
}

const (
	maxRateLimitCount  = 1_000_000_000
	maxRateLimitWindow = 24 * 60 * 60
)

func (f fieldErrors) rateLimit(field string, v *rateLimitJSON) *store.RateLimit {
	if v == nil {
		return nil
	}
	if v.Count < 1 || v.Count > maxRateLimitCount {
		f[field+".count"] = fmt.Sprintf("Must be between 1 and %d.", maxRateLimitCount)
	}
	if v.WindowSeconds < 1 || v.WindowSeconds > maxRateLimitWindow {
		f[field+".window_seconds"] = "Must be between 1 second and 1 day."
	}
	return &store.RateLimit{Count: v.Count, Window: time.Duration(v.WindowSeconds) * time.Second}
}

const maxRetentionDays = 3650

func (f fieldErrors) retentionDays(field string, v *int) *int {
	if v != nil && (*v < 1 || *v > maxRetentionDays) {
		f[field] = fmt.Sprintf("Must be between 1 and %d days.", maxRetentionDays)
	}
	return v
}

// nullable tells a JSON null (clear the value) apart from a missing field (keep it).
type nullable[T any] struct {
	Set   bool
	Value *T
}

func (n *nullable[T]) UnmarshalJSON(b []byte) error {
	n.Set = true
	if string(b) == "null" {
		n.Value = nil
		return nil
	}
	n.Value = new(T)
	return json.Unmarshal(b, n.Value)
}

// platforms are the setup guides the UI offers. A project's platform only picks the guide;
// ingestion accepts events from any Sentry SDK.
var platforms = []string{
	event.PlatformJavaScript, event.PlatformNode, event.PlatformPython, event.PlatformGo, event.PlatformJava, event.PlatformOther,
}

func (f fieldErrors) platform(field, value string) {
	if !slices.Contains(platforms, value) {
		f[field] = "Choose a platform."
	}
}
