package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tracelet-sh/tracelet/internal/store"
)

const maxURLLength = 2048

const (
	SignatureHeader = "Tracelet-Signature"
	// DeliveryHeader names the delivery; retries of one alert share it, so receivers can
	// skip one they have already handled.
	DeliveryHeader = "Tracelet-Delivery"
)

// slackHosts are where Slack serves incoming webhooks.
var slackHosts = []string{"hooks.slack.com", "hooks.slack-gov.com"}

// CheckURL reports what is wrong with a channel's URL, if anything.
func CheckURL(kind store.ChannelKind, raw string) error {
	if len(raw) > maxURLLength {
		return fmt.Errorf("must be at most %d characters", maxURLLength)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("must be a full http or https URL")
	}
	switch kind {
	case store.ChannelSlack:
		if u.Scheme != "https" || !isSlackHost(u.Hostname()) || !strings.HasPrefix(u.Path, "/services/") {
			return errors.New("must be a Slack incoming webhook URL, like https://hooks.slack.com/services/…")
		}
	case store.ChannelWebhook:
	default:
		return fmt.Errorf("unknown channel kind %q", kind)
	}
	return nil
}

func isSlackHost(host string) bool {
	for _, h := range slackHosts {
		if strings.EqualFold(host, h) {
			return true
		}
	}
	return false
}

// request builds the HTTP request that tells a channel about an alert.
func request(ctx context.Context, ch store.AlertChannel, a Alert, userAgent string) (*http.Request, error) {
	var (
		body []byte
		err  error
	)
	switch ch.Kind {
	case store.ChannelSlack:
		body, err = json.Marshal(slackMessage(a))
	case store.ChannelWebhook:
		body, err = json.Marshal(webhookPayload(a))
	default:
		return nil, permanent(fmt.Errorf("unknown channel kind %q", ch.Kind))
	}
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ch.URL, bytes.NewReader(body))
	if err != nil {
		return nil, permanent(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	if ch.Kind == store.ChannelWebhook {
		req.Header.Set(DeliveryHeader, a.DeliveryID)
		req.Header.Set(SignatureHeader, Sign(ch.Secret, a.SentAt, body))
	}
	return req, nil
}

// Sign returns the Tracelet-Signature header for a webhook body: "t=<unix seconds>,v1=<hex
// HMAC-SHA256 of "<t>.<body>">". Receivers recompute it with the channel's secret and reject
// old timestamps, so a captured request cannot be replayed later.
func Sign(secret string, at time.Time, body []byte) string {
	ts := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	return "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

type webhookBody struct {
	Type         string          `json:"type"`
	SentAt       time.Time       `json:"sent_at"`
	Organization webhookOrg      `json:"organization"`
	Project      *webhookProject `json:"project,omitempty"`
	Issue        *webhookIssue   `json:"issue,omitempty"`
	URL          string          `json:"url"`
}

type webhookOrg struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type webhookProject struct {
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
}

type webhookIssue struct {
	ID          int64     `json:"id"`
	ShortID     string    `json:"short_id"`
	Title       string    `json:"title"`
	Culprit     string    `json:"culprit"`
	Level       string    `json:"level"`
	Priority    string    `json:"priority"`
	Status      string    `json:"status"`
	Events      int64     `json:"events"`
	Users       int64     `json:"users"`
	FirstSeenAt time.Time `json:"first_seen_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
	Release     string    `json:"release,omitempty"`
}

var webhookTypes = map[store.AlertReason]string{
	store.AlertNewIssue:   "issue.created",
	store.AlertRegression: "issue.regressed",
	reasonTest:            "test",
}

func webhookPayload(a Alert) webhookBody {
	b := webhookBody{
		Type:         webhookTypes[a.Reason],
		SentAt:       a.SentAt.UTC(),
		Organization: webhookOrg{Slug: a.OrgSlug, Name: a.OrgName},
		URL:          a.URL,
	}
	if a.Reason == reasonTest {
		return b
	}
	b.Project = &webhookProject{Slug: a.Project.Slug, Name: a.Project.Name, Platform: a.Project.Platform}
	b.Issue = &webhookIssue{
		ID:          a.Issue.ID,
		ShortID:     a.ShortID,
		Title:       a.Issue.Title,
		Culprit:     a.Issue.Culprit,
		Level:       a.Issue.Level,
		Priority:    string(a.Issue.Priority),
		Status:      string(a.Issue.Status),
		Events:      a.Issue.TimesSeen,
		Users:       a.Issue.UsersSeen,
		FirstSeenAt: a.Issue.FirstSeenAt.UTC(),
		LastSeenAt:  a.Issue.LastSeenAt.UTC(),
		Release:     a.Issue.LastRelease,
	}
	return b
}

// slackMessage uses Block Kit; Text is what notifications and old clients show.
func slackMessage(a Alert) map[string]any {
	if a.Reason == reasonTest {
		text := slackEscape("Test alert from Tracelet: alerts for " + a.OrgName + " will arrive here.")
		return map[string]any{
			"text": text,
			"blocks": []any{
				section(fmt.Sprintf("*Test alert from Tracelet*\nAlerts for %s will arrive here. <%s|Alert settings>",
					slackEscape(a.OrgName), a.URL)),
			},
		}
	}
	title := slackEscape(truncate(a.Issue.Title, 300))
	lines := []string{fmt.Sprintf("*<%s|%s>*", a.URL, title)}
	if a.Issue.Culprit != "" {
		lines = append(lines, "`"+strings.ReplaceAll(slackEscape(truncate(a.Issue.Culprit, 300)), "`", "'")+"`")
	}
	facts := []string{a.ShortID, plural(a.Issue.TimesSeen, "event", "events")}
	if a.Issue.UsersSeen > 0 {
		facts = append(facts, plural(a.Issue.UsersSeen, "user", "users"))
	}
	if a.Issue.LastRelease != "" {
		facts = append(facts, "release "+slackEscape(a.Issue.LastRelease))
	}
	return map[string]any{
		"text": slackEscape(a.headline() + ": " + truncate(a.Issue.Title, 300)),
		"blocks": []any{
			map[string]any{"type": "context", "elements": []any{
				map[string]any{"type": "mrkdwn", "text": "*" + slackEscape(a.headline()) + "*"},
			}},
			section(strings.Join(lines, "\n")),
			map[string]any{"type": "context", "elements": []any{
				map[string]any{"type": "mrkdwn", "text": strings.Join(facts, " · ")},
			}},
		},
	}
}

func section(text string) map[string]any {
	return map[string]any{"type": "section", "text": map[string]any{"type": "mrkdwn", "text": text}}
}

// slackEscape keeps text from being read as links or mentions.
var slackEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace

// truncate keeps Slack messages within its limits; issue titles can be whole error messages.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
