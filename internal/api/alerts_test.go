package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/tracelet-sh/tracelet/internal/store"
)

type fakeTester struct {
	err  error
	sent []string
}

func (f *fakeTester) Test(_ context.Context, ch store.AlertChannel, orgSlug, _ string) error {
	f.sent = append(f.sent, orgSlug+"/"+ch.Name)
	return f.err
}

const alertsPath = "/api/v1/organizations/default/alerts"

func TestAlertChannelsAPI(t *testing.T) {
	e := newEnv(t)
	tester := &fakeTester{}
	e.api.alerts = tester
	owner := e.setUp()
	member := e.joinViaInvite(owner, "default", "member@acme.test", store.RoleMember)

	member.expect(http.StatusForbidden, "GET", alertsPath+"/channels", nil)
	member.expect(http.StatusForbidden, "POST", alertsPath+"/channels", channelRequest{Kind: "slack"})

	bad := owner.expect(http.StatusBadRequest, "POST", alertsPath+"/channels",
		map[string]string{"kind": "slack", "name": "", "url": "https://example.com/x"})
	var errBody struct{ Error Error }
	bad.decode(t, &errBody)
	if errBody.Error.Fields["name"] != "Required." || errBody.Error.Fields["url"] == "" {
		t.Fatalf("fields = %v", errBody.Error.Fields)
	}
	if code := owner.do("POST", alertsPath+"/channels", map[string]string{"kind": "sms", "name": "x"}).errorCode(t); code != "invalid" {
		t.Fatalf("unknown kind = %s", code)
	}
	email := map[string]string{"kind": "email", "name": "On call", "url": "mailto:sam@example.com"}
	owner.expect(http.StatusBadRequest, "POST", alertsPath+"/channels", email).decode(t, &errBody)
	if errBody.Error.Fields["kind"] == "" {
		t.Fatalf("email accepted without SMTP: %v", errBody.Error.Fields)
	}
	var inst map[string]any
	owner.expect(http.StatusOK, "GET", "/api/v1/instance", nil).decode(t, &inst)
	if inst["email_enabled"] != false {
		t.Fatalf("instance = %v", inst)
	}
	e.api.email = true
	owner.expect(http.StatusOK, "GET", "/api/v1/instance", nil).decode(t, &inst)
	if inst["email_enabled"] != true {
		t.Fatalf("instance = %v", inst)
	}
	var mailCh channelJSON
	owner.expect(http.StatusCreated, "POST", alertsPath+"/channels", email).decode(t, &mailCh)
	owner.expect(http.StatusBadRequest, "PATCH", alertsPath+"/channels/"+itoa(mailCh.ID), map[string]string{"url": "mailto:not-an-address"})
	owner.expect(http.StatusBadRequest, "POST", alertsPath+"/channels",
		map[string]string{"kind": "discord", "name": "x", "url": "https://example.com/api/webhooks/1/x"})
	owner.expect(http.StatusCreated, "POST", alertsPath+"/channels",
		map[string]string{"kind": "discord", "name": "x", "url": "https://discord.com/api/webhooks/1/x"})
	owner.expect(http.StatusNoContent, "DELETE", alertsPath+"/channels/"+itoa(mailCh.ID), nil)

	var slack, hook channelJSON
	owner.expect(http.StatusCreated, "POST", alertsPath+"/channels",
		map[string]string{"kind": "slack", "name": "#alerts", "url": "https://hooks.slack.com/services/T/B/x"}).decode(t, &slack)
	owner.expect(http.StatusCreated, "POST", alertsPath+"/channels",
		map[string]string{"kind": "webhook", "name": "Pager", "url": "https://pager.example.com/in"}).decode(t, &hook)
	if slack.Secret != "" || hook.Secret == "" || hook.LastDelivery != nil {
		t.Fatalf("created = %+v, %+v", slack, hook)
	}

	var updated channelJSON
	owner.expect(http.StatusOK, "PATCH", alertsPath+"/channels/"+itoa(slack.ID), map[string]string{"name": "#ops"}).decode(t, &updated)
	if updated.Name != "#ops" || updated.URL != slack.URL {
		t.Fatalf("updated = %+v", updated)
	}
	owner.expect(http.StatusBadRequest, "PATCH", alertsPath+"/channels/"+itoa(slack.ID), map[string]string{"url": "https://pager.example.com/in"})
	owner.expect(http.StatusBadRequest, "PATCH", alertsPath+"/channels/"+itoa(slack.ID), map[string]string{"kind": "webhook"})

	var list []channelJSON
	owner.expect(http.StatusOK, "GET", alertsPath+"/channels", nil).decode(t, &list)
	if len(list) != 3 || list[0].Name != "#ops" || list[1].Name != "Pager" {
		t.Fatalf("list = %+v", list)
	}

	var result struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	owner.expect(http.StatusOK, "POST", alertsPath+"/channels/"+itoa(hook.ID)+"/test", nil).decode(t, &result)
	if !result.OK || !slices.Equal(tester.sent, []string{"default/Pager"}) {
		t.Fatalf("test = %+v, sent %v", result, tester.sent)
	}
	tester.err = errors.New("the channel answered 404 Not Found")
	owner.expect(http.StatusOK, "POST", alertsPath+"/channels/"+itoa(hook.ID)+"/test", nil).decode(t, &result)
	if result.OK || result.Error != "the channel answered 404 Not Found" {
		t.Fatalf("failed test = %+v", result)
	}

	owner.expect(http.StatusNoContent, "DELETE", alertsPath+"/channels/"+itoa(hook.ID), nil)
	owner.expect(http.StatusNotFound, "DELETE", alertsPath+"/channels/"+itoa(hook.ID), nil)
	owner.expect(http.StatusNotFound, "POST", alertsPath+"/channels/x/test", nil)
}

func TestAlertRulesAPI(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	var p projectJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", createProjectRequest{Name: "Shop", Platform: "python"}).decode(t, &p)
	var ch channelJSON
	owner.expect(http.StatusCreated, "POST", alertsPath+"/channels",
		map[string]string{"kind": "slack", "name": "#alerts", "url": "https://hooks.slack.com/services/T/B/x"}).decode(t, &ch)

	var otherOrg organizationJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations", organizationRequest{Name: "Second"}).decode(t, &otherOrg)
	var foreign projectJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/"+otherOrg.Slug+"/projects", createProjectRequest{Name: "Elsewhere", Platform: "go"}).decode(t, &foreign)

	var errBody struct{ Error Error }
	owner.expect(http.StatusBadRequest, "POST", alertsPath+"/rules", map[string]any{
		"name": "x", "on_new_issue": false, "on_regression": false, "channel_ids": []int64{},
	}).decode(t, &errBody)
	if f := errBody.Error.Fields; f["triggers"] == "" || f["channel_ids"] == "" {
		t.Fatalf("fields = %v", f)
	}
	owner.expect(http.StatusBadRequest, "POST", alertsPath+"/rules", map[string]any{
		"name": "x", "project_id": foreign.ID, "channel_ids": []int64{ch.ID},
	}).decode(t, &errBody)
	if errBody.Error.Fields["project_id"] == "" {
		t.Fatalf("foreign project accepted: %v", errBody.Error.Fields)
	}
	owner.expect(http.StatusBadRequest, "POST", alertsPath+"/rules", map[string]any{
		"name": "x", "channel_ids": []int64{ch.ID + 100},
	})

	var rule ruleJSON
	owner.expect(http.StatusCreated, "POST", alertsPath+"/rules", map[string]any{
		"name": "Shop errors", "project_id": p.ID, "channel_ids": []int64{ch.ID, ch.ID},
	}).decode(t, &rule)
	if !rule.OnNewIssue || !rule.OnRegression || !rule.Enabled || *rule.ProjectID != p.ID || !slices.Equal(rule.ChannelIDs, []int64{ch.ID}) {
		t.Fatalf("created = %+v", rule)
	}

	owner.expect(http.StatusOK, "PATCH", alertsPath+"/rules/"+itoa(rule.ID), map[string]any{
		"project_id": nil, "enabled": false, "on_regression": false,
	}).decode(t, &rule)
	if rule.ProjectID != nil || rule.Enabled || rule.OnRegression || !rule.OnNewIssue || rule.Name != "Shop errors" {
		t.Fatalf("updated = %+v", rule)
	}
	owner.expect(http.StatusBadRequest, "PATCH", alertsPath+"/rules/"+itoa(rule.ID), map[string]any{"on_new_issue": false})
	if rule.OnSpike || rule.SpikeEvents != nil {
		t.Fatalf("spike defaults = %+v", rule)
	}

	owner.expect(http.StatusBadRequest, "PATCH", alertsPath+"/rules/"+itoa(rule.ID), map[string]any{
		"on_spike": true, "spike_events": 0, "spike_minutes": 24*60 + 1,
	}).decode(t, &errBody)
	if f := errBody.Error.Fields; f["spike_events"] == "" || f["spike_minutes"] == "" {
		t.Fatalf("fields = %v", f)
	}
	owner.expect(http.StatusOK, "PATCH", alertsPath+"/rules/"+itoa(rule.ID), map[string]any{
		"on_new_issue": false, "on_spike": true, "spike_events": 100, "spike_minutes": 10,
	}).decode(t, &rule)
	if !rule.OnSpike || rule.OnNewIssue || *rule.SpikeEvents != 100 || *rule.SpikeMinutes != 10 {
		t.Fatalf("spike rule = %+v", rule)
	}

	var rules []ruleJSON
	owner.expect(http.StatusOK, "GET", alertsPath+"/rules", nil).decode(t, &rules)
	if len(rules) != 1 || rules[0].ID != rule.ID {
		t.Fatalf("rules = %+v", rules)
	}
	owner.expect(http.StatusNotFound, "PATCH", "/api/v1/organizations/"+otherOrg.Slug+"/alerts/rules/"+itoa(rule.ID), map[string]any{"enabled": true})
	owner.expect(http.StatusNoContent, "DELETE", alertsPath+"/rules/"+itoa(rule.ID), nil)
	owner.expect(http.StatusNotFound, "DELETE", alertsPath+"/rules/"+itoa(rule.ID), nil)
}

func TestWebhookVerificationAPI(t *testing.T) {
	e := newEnv(t)
	e.client().expect(http.StatusUnauthorized, "GET", "/api/v1/alerts/webhook-verification", nil)
	owner := e.setUp()
	var got struct {
		SignatureHeader string `json:"signature_header"`
		DeliveryHeader  string `json:"delivery_header"`
		Tolerance       int    `json:"tolerance_seconds"`
		Snippets        []struct{ Language, Label, Code string }
	}
	owner.expect(http.StatusOK, "GET", "/api/v1/alerts/webhook-verification", nil).decode(t, &got)
	if got.SignatureHeader != "Tracelet-Signature" || got.DeliveryHeader != "Tracelet-Delivery" || got.Tolerance != 300 || len(got.Snippets) != 3 {
		t.Fatalf("verification = %+v", got)
	}
}
