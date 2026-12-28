package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tracelet-sh/tracelet/internal/notify"
	"github.com/tracelet-sh/tracelet/internal/notify/verify"
	"github.com/tracelet-sh/tracelet/internal/store"
)

// Alerts are managed by owners and admins only: a channel's URL is a secret that lets anyone
// post to it.

// AlertTester sends a test alert to a channel and says what went wrong, if anything.
type AlertTester interface {
	Test(ctx context.Context, ch store.AlertChannel, orgSlug, orgName string) error
}

type channelJSON struct {
	ID           int64         `json:"id"`
	Name         string        `json:"name"`
	Kind         string        `json:"kind"`
	URL          string        `json:"url"`
	Secret       string        `json:"secret,omitempty"`
	CreatedAt    time.Time     `json:"created_at"`
	LastDelivery *deliveryJSON `json:"last_delivery"`
}

type deliveryJSON struct {
	Status string    `json:"status"`
	Error  string    `json:"error,omitempty"`
	At     time.Time `json:"at"`
}

func toChannel(c store.AlertChannel) channelJSON {
	out := channelJSON{ID: c.ID, Name: c.Name, Kind: string(c.Kind), URL: c.URL, Secret: c.Secret, CreatedAt: c.CreatedAt}
	if d := c.LastDelivery; d != nil {
		out.LastDelivery = &deliveryJSON{Status: string(d.Status), Error: d.Error, At: d.At}
	}
	return out
}

type ruleJSON struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	ProjectID    *int64    `json:"project_id"`
	OnNewIssue   bool      `json:"on_new_issue"`
	OnRegression bool      `json:"on_regression"`
	OnSpike      bool      `json:"on_spike"`
	SpikeEvents  *int64    `json:"spike_events"`
	SpikeMinutes *int64    `json:"spike_minutes"`
	Enabled      bool      `json:"enabled"`
	ChannelIDs   []int64   `json:"channel_ids"`
	CreatedAt    time.Time `json:"created_at"`
}

func toRule(r store.AlertRule) ruleJSON {
	out := ruleJSON{
		ID: r.ID, Name: r.Name, ProjectID: r.ProjectID, OnNewIssue: r.OnNewIssue, OnRegression: r.OnRegression,
		OnSpike: r.OnSpike, Enabled: r.Enabled, ChannelIDs: r.ChannelIDs, CreatedAt: r.CreatedAt,
	}
	if r.OnSpike {
		out.SpikeEvents, out.SpikeMinutes = &r.SpikeEvents, &r.SpikeMinutes
	}
	return out
}

// requireAlerts lets only those who manage the organization through.
func (a *API) requireAlerts(h func(w http.ResponseWriter, r *http.Request, m store.Membership) error) handlerFunc {
	return a.requireMember(func(w http.ResponseWriter, r *http.Request, _ store.User, m store.Membership) error {
		if !canManage(m.Role) {
			return errForbidden
		}
		return h(w, r, m)
	})
}

func pathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		return 0, errNotFound
	}
	return id, nil
}

func (a *API) listChannels(w http.ResponseWriter, r *http.Request, m store.Membership) error {
	channels, err := a.store.AlertChannels(r.Context(), m.ID)
	if err != nil {
		return err
	}
	out := make([]channelJSON, 0, len(channels))
	for _, c := range channels {
		out = append(out, toChannel(c))
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

type channelRequest struct {
	Name *string `json:"name"`
	Kind string  `json:"kind"`
	URL  *string `json:"url"`
}

func (f fieldErrors) channelURL(field string, kind store.ChannelKind, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		f[field] = "Required."
	} else if err := notify.CheckURL(kind, value); err != nil {
		f[field] = "Must " + strings.TrimPrefix(err.Error(), "must ") + "."
	}
	return value
}

func (a *API) createChannel(w http.ResponseWriter, r *http.Request, m store.Membership) error {
	var req channelRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	f := fieldErrors{}
	kind := store.ChannelKind(req.Kind)
	switch kind {
	case store.ChannelSlack, store.ChannelDiscord, store.ChannelWebhook:
	case store.ChannelEmail:
		if !a.email {
			f["kind"] = "Email is not set up on this server. Ask whoever runs it to configure SMTP."
		}
	default:
		f["kind"] = "Must be slack, discord, email or webhook."
	}
	name := f.text("name", deref(req.Name), maxAlertNameLength)
	var url string
	if f["kind"] == "" {
		url = f.channelURL("url", kind, deref(req.URL))
	}
	if err := f.err(); err != nil {
		return err
	}
	c, err := a.store.CreateAlertChannel(r.Context(), m.ID, name, kind, url)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, toChannel(c))
	return nil
}

func (a *API) updateChannel(w http.ResponseWriter, r *http.Request, m store.Membership) error {
	id, err := pathID(r, "channel")
	if err != nil {
		return err
	}
	c, err := a.store.AlertChannel(r.Context(), m.ID, id)
	if err != nil {
		return err
	}
	var req channelRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	f := fieldErrors{}
	if req.Kind != "" && store.ChannelKind(req.Kind) != c.Kind {
		f["kind"] = "A channel's kind cannot change. Add a new channel instead."
	}
	if req.Name != nil {
		c.Name = f.text("name", *req.Name, maxAlertNameLength)
	}
	if req.URL != nil {
		c.URL = f.channelURL("url", c.Kind, *req.URL)
	}
	if err := f.err(); err != nil {
		return err
	}
	if err := a.store.UpdateAlertChannel(r.Context(), m.ID, c.ID, c.Name, c.URL); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, toChannel(c))
	return nil
}

func (a *API) deleteChannel(w http.ResponseWriter, r *http.Request, m store.Membership) error {
	id, err := pathID(r, "channel")
	if err != nil {
		return err
	}
	if err := a.store.DeleteAlertChannel(r.Context(), m.ID, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// testChannel answers 200 either way: a channel that fails is an answer, not an API error.
func (a *API) testChannel(w http.ResponseWriter, r *http.Request, m store.Membership) error {
	id, err := pathID(r, "channel")
	if err != nil {
		return err
	}
	c, err := a.store.AlertChannel(r.Context(), m.ID, id)
	if err != nil {
		return err
	}
	out := struct {
		OK    bool   `json:"ok"`
		Error string `json:"error,omitempty"`
	}{OK: true}
	if a.alerts == nil {
		return errors.New("alerts are not configured")
	}
	if err := a.alerts.Test(r.Context(), c, m.Slug, m.Name); err != nil {
		out.OK, out.Error = false, err.Error()
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (a *API) listRules(w http.ResponseWriter, r *http.Request, m store.Membership) error {
	rules, err := a.store.AlertRules(r.Context(), m.ID)
	if err != nil {
		return err
	}
	out := make([]ruleJSON, 0, len(rules))
	for _, rule := range rules {
		out = append(out, toRule(rule))
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

type ruleRequest struct {
	Name         *string         `json:"name"`
	ProjectID    nullable[int64] `json:"project_id"`
	OnNewIssue   *bool           `json:"on_new_issue"`
	OnRegression *bool           `json:"on_regression"`
	OnSpike      *bool           `json:"on_spike"`
	SpikeEvents  *int64          `json:"spike_events"`
	SpikeMinutes *int64          `json:"spike_minutes"`
	Enabled      *bool           `json:"enabled"`
	ChannelIDs   *[]int64        `json:"channel_ids"`
}

const (
	maxRuleChannels    = 20
	maxAlertNameLength = 64
	maxSpikeEvents     = 1_000_000
	// A day: longer windows would count through most of an issue's events on every save.
	maxSpikeMinutes = 24 * 60
)

// applyRule checks req and applies it to rule, so that a create starts from defaults and an
// update from the stored rule.
func (a *API) applyRule(ctx context.Context, orgID int64, rule *store.AlertRule, req ruleRequest) error {
	f := fieldErrors{}
	if req.Name != nil {
		rule.Name = f.text("name", *req.Name, maxAlertNameLength)
	}
	if req.ProjectID.Set {
		rule.ProjectID = nil
		if id := req.ProjectID.Value; id != nil {
			p, err := a.store.ProjectByID(ctx, *id)
			switch {
			case errors.Is(err, store.ErrNotFound) || (err == nil && p.OrganizationID != orgID):
				f["project_id"] = "No such project in this organization."
			case err != nil:
				return err
			default:
				rule.ProjectID = &p.ID
			}
		}
	}
	if req.OnNewIssue != nil {
		rule.OnNewIssue = *req.OnNewIssue
	}
	if req.OnRegression != nil {
		rule.OnRegression = *req.OnRegression
	}
	if req.Enabled != nil {
		rule.Enabled = *req.Enabled
	}
	if req.OnSpike != nil {
		rule.OnSpike = *req.OnSpike
	}
	if req.SpikeEvents != nil {
		rule.SpikeEvents = *req.SpikeEvents
	}
	if req.SpikeMinutes != nil {
		rule.SpikeMinutes = *req.SpikeMinutes
	}
	if rule.OnSpike {
		if rule.SpikeEvents < 1 || rule.SpikeEvents > maxSpikeEvents {
			f["spike_events"] = "Must be between 1 and " + strconv.Itoa(maxSpikeEvents) + "."
		}
		if rule.SpikeMinutes < 1 || rule.SpikeMinutes > maxSpikeMinutes {
			f["spike_minutes"] = "Must be between 1 and " + strconv.Itoa(maxSpikeMinutes) + " minutes."
		}
	}
	if !rule.OnNewIssue && !rule.OnRegression && !rule.OnSpike {
		f["triggers"] = "Choose at least one thing to alert on."
	}
	if req.ChannelIDs != nil {
		ids := slices.Clone(*req.ChannelIDs)
		slices.Sort(ids)
		rule.ChannelIDs = slices.Compact(ids)
	}
	switch {
	case len(rule.ChannelIDs) == 0:
		f["channel_ids"] = "Choose at least one channel."
	case len(rule.ChannelIDs) > maxRuleChannels:
		f["channel_ids"] = "Choose at most " + strconv.Itoa(maxRuleChannels) + " channels."
	default:
		channels, err := a.store.AlertChannels(ctx, orgID)
		if err != nil {
			return err
		}
		for _, id := range rule.ChannelIDs {
			if !slices.ContainsFunc(channels, func(c store.AlertChannel) bool { return c.ID == id }) {
				f["channel_ids"] = "No such channel in this organization."
			}
		}
	}
	return f.err()
}

func (a *API) createRule(w http.ResponseWriter, r *http.Request, m store.Membership) error {
	var req ruleRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	if req.Name == nil {
		req.Name = new(string)
	}
	rule := store.AlertRule{OrganizationID: m.ID, OnNewIssue: true, OnRegression: true, Enabled: true}
	if err := a.applyRule(r.Context(), m.ID, &rule, req); err != nil {
		return err
	}
	rule, err := a.store.CreateAlertRule(r.Context(), rule)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, toRule(rule))
	return nil
}

func (a *API) updateRule(w http.ResponseWriter, r *http.Request, m store.Membership) error {
	id, err := pathID(r, "rule")
	if err != nil {
		return err
	}
	rule, err := a.store.AlertRule(r.Context(), m.ID, id)
	if err != nil {
		return err
	}
	var req ruleRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	if err := a.applyRule(r.Context(), m.ID, &rule, req); err != nil {
		return err
	}
	if err := a.store.UpdateAlertRule(r.Context(), rule); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, toRule(rule))
	return nil
}

func (a *API) deleteRule(w http.ResponseWriter, r *http.Request, m store.Membership) error {
	id, err := pathID(r, "rule")
	if err != nil {
		return err
	}
	if err := a.store.DeleteAlertRule(r.Context(), m.ID, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// webhookVerification tells receivers how to check a webhook came from Tracelet.
func (a *API) webhookVerification(w http.ResponseWriter, _ *http.Request, _ store.User) error {
	writeJSON(w, http.StatusOK, map[string]any{
		"signature_header":  notify.SignatureHeader,
		"delivery_header":   notify.DeliveryHeader,
		"tolerance_seconds": verify.ToleranceSeconds,
		"snippets":          verify.Snippets(),
	})
	return nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
