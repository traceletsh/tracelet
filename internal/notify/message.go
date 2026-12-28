// Package notify sends alerts about issues to the channels an organization set up: Slack and
// any HTTP endpoint that takes a signed JSON webhook.
package notify

import (
	"crypto/rand"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tracelet-sh/tracelet/internal/store"
)

// reasonTest marks the message sent from the channel settings to check a channel works.
const reasonTest store.AlertReason = "test"

// Alert is what a channel is told, in a form each kind of channel renders its own way.
type Alert struct {
	// DeliveryID is the same on every retry of an alert; each test alert gets its own.
	DeliveryID string
	Reason     store.AlertReason
	OrgSlug    string
	OrgName    string
	// Project and Issue are empty for a test alert.
	Project store.Project
	Issue   store.Issue
	ShortID string
	URL     string
	SentAt  time.Time
}

func newAlert(d store.Delivery, publicURL *url.URL, now time.Time) Alert {
	return Alert{
		DeliveryID: strconv.FormatInt(d.ID, 10),
		Reason:     d.Reason,
		OrgSlug:    d.OrgSlug,
		OrgName:    d.OrgName,
		Project:    d.Project,
		Issue:      d.Issue,
		ShortID:    strings.ToUpper(d.Project.Slug) + "-" + strconv.FormatInt(d.Issue.Number, 10),
		URL:        orgURL(publicURL, d.OrgSlug, "issues/"+strconv.FormatInt(d.Issue.ID, 10)),
		SentAt:     now,
	}
}

func testAlert(orgSlug, orgName string, publicURL *url.URL, now time.Time) Alert {
	return Alert{
		DeliveryID: "test-" + rand.Text(),
		Reason:     reasonTest,
		OrgSlug:    orgSlug,
		OrgName:    orgName,
		URL:        orgURL(publicURL, orgSlug, "settings/alerts"),
		SentAt:     now,
	}
}

// orgURL links to a page of an organization in the web UI.
func orgURL(publicURL *url.URL, orgSlug, page string) string {
	return publicURL.String() + "/o/" + url.PathEscape(orgSlug) + "/" + page
}

// headline reads like "New issue in Shop" or "Regression in Shop".
func (a Alert) headline() string {
	switch a.Reason {
	case store.AlertNewIssue:
		return "New issue in " + a.Project.Name
	case store.AlertRegression:
		return "Regression in " + a.Project.Name
	default:
		return "Test alert from Tracelet"
	}
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.FormatInt(n, 10) + " " + many
}
