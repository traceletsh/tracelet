package store_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/store"
)

type alertEnv struct {
	*triage
}

func newAlertEnv(t *testing.T) *alertEnv { return &alertEnv{newTriage(t)} }

func (e *alertEnv) channel(name string, kind store.ChannelKind) store.AlertChannel {
	e.t.Helper()
	c, err := e.s.CreateAlertChannel(e.t.Context(), e.org.ID, name, kind, "https://hooks.example.com/"+name)
	if err != nil {
		e.t.Fatal(err)
	}
	return c
}

func (e *alertEnv) rule(r store.AlertRule) store.AlertRule {
	e.t.Helper()
	r.OrganizationID = e.org.ID
	if r.Name == "" {
		r.Name = "rule"
	}
	r, err := e.s.CreateAlertRule(e.t.Context(), r)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

// claim returns the due deliveries, as "channel:reason:issue title".
func (e *alertEnv) claim() ([]store.Delivery, []string) {
	e.t.Helper()
	ds, err := e.s.ClaimDeliveries(e.t.Context(), "test", 100, time.Minute)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for _, d := range ds {
		out = append(out, d.Channel.Name+":"+string(d.Reason)+":"+d.Issue.Title)
	}
	slices.Sort(out)
	return ds, out
}

func TestAlertChannels(t *testing.T) {
	e := newAlertEnv(t)
	hook := e.channel("ops", store.ChannelWebhook)
	slack := e.channel("alerts", store.ChannelSlack)
	if !strings.HasPrefix(hook.Secret, "whsec_") || len(hook.Secret) != 54 || slack.Secret != "" {
		t.Fatalf("secrets = %q, %q", hook.Secret, slack.Secret)
	}

	got, err := e.s.AlertChannels(t.Context(), e.org.ID)
	if err != nil || len(got) != 2 || got[0].Name != "alerts" || got[1].Secret != hook.Secret || got[0].LastDelivery != nil {
		t.Fatalf("channels = %+v, %v", got, err)
	}
	if err := e.s.UpdateAlertChannel(t.Context(), e.org.ID, hook.ID, "ops 2", "https://example.com/new"); err != nil {
		t.Fatal(err)
	}
	if c, _ := e.s.AlertChannel(t.Context(), e.org.ID, hook.ID); c.Name != "ops 2" || c.URL != "https://example.com/new" {
		t.Fatalf("updated = %+v", c)
	}

	other, err := e.s.CreateOrganization(t.Context(), "Other", e.owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.AlertChannel(t.Context(), other.ID, hook.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("channel of another organization: %v", err)
	}
	if err := e.s.DeleteAlertChannel(t.Context(), other.ID, hook.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete from another organization: %v", err)
	}

	r := e.rule(store.AlertRule{OnNewIssue: true, Enabled: true, ChannelIDs: []int64{hook.ID, slack.ID}})
	if err := e.s.DeleteAlertChannel(t.Context(), e.org.ID, hook.ID); err != nil {
		t.Fatal(err)
	}
	if r, _ := e.s.AlertRule(t.Context(), e.org.ID, r.ID); !slices.Equal(r.ChannelIDs, []int64{slack.ID}) {
		t.Fatalf("rule channels after delete = %v", r.ChannelIDs)
	}
}

func TestAlertRules(t *testing.T) {
	e := newAlertEnv(t)
	a, b := e.channel("a", store.ChannelSlack), e.channel("b", store.ChannelWebhook)
	r := e.rule(store.AlertRule{Name: "Shop", ProjectID: &e.project.ID, OnNewIssue: true, Enabled: true, ChannelIDs: []int64{a.ID}})

	r.Name, r.ProjectID, r.OnRegression, r.Enabled, r.ChannelIDs = "All", nil, true, false, []int64{a.ID, b.ID}
	if err := e.s.UpdateAlertRule(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	got, err := e.s.AlertRules(t.Context(), e.org.ID)
	if err != nil || len(got) != 1 {
		t.Fatalf("rules = %+v, %v", got, err)
	}
	if g := got[0]; g.Name != "All" || g.ProjectID != nil || !g.OnNewIssue || !g.OnRegression || g.Enabled || !slices.Equal(g.ChannelIDs, []int64{a.ID, b.ID}) {
		t.Fatalf("rule = %+v", g)
	}

	worker, err := e.s.CreateProject(t.Context(), e.org.ID, "Worker", "go")
	if err != nil {
		t.Fatal(err)
	}
	scoped := e.rule(store.AlertRule{ProjectID: &worker.ID, OnNewIssue: true, Enabled: true, ChannelIDs: []int64{a.ID}})
	if err := e.s.DeleteProject(t.Context(), worker.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.AlertRule(t.Context(), e.org.ID, scoped.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("rule of a deleted project: %v", err)
	}
	if err := e.s.DeleteAlertRule(t.Context(), e.org.ID, r.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.s.DeleteAlertRule(t.Context(), e.org.ID, r.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestAlertsQueuedWithEvents(t *testing.T) {
	e := newAlertEnv(t)
	slack, hook, quiet := e.channel("slack", store.ChannelSlack), e.channel("hook", store.ChannelWebhook), e.channel("quiet", store.ChannelSlack)
	worker, err := e.s.CreateProject(t.Context(), e.org.ID, "Worker", "go")
	if err != nil {
		t.Fatal(err)
	}
	e.rule(store.AlertRule{OnNewIssue: true, OnRegression: true, Enabled: true, ChannelIDs: []int64{slack.ID}})
	// Overlaps the rule above on slack, which must still get one alert per issue.
	e.rule(store.AlertRule{ProjectID: &e.project.ID, OnNewIssue: true, Enabled: true, ChannelIDs: []int64{slack.ID, hook.ID}})
	e.rule(store.AlertRule{ProjectID: &worker.ID, OnNewIssue: true, Enabled: true, ChannelIDs: []int64{quiet.ID}})
	e.rule(store.AlertRule{OnNewIssue: true, OnRegression: true, Enabled: false, ChannelIDs: []int64{quiet.ID}})

	if res := e.send("bug", "1.0", ""); res.NewIssues != 1 || res.Alerts != 2 {
		t.Fatalf("first event = %+v", res)
	}
	if res := e.send("bug", "1.0", ""); res.Alerts != 0 {
		t.Fatalf("a known issue queued %d alerts", res.Alerts)
	}
	_, got := e.claim()
	if want := []string{"hook:new_issue:Error ev2", "slack:new_issue:Error ev2"}; !slices.Equal(got, want) {
		t.Fatalf("new issue alerts = %v, want %v", got, want)
	}

	e.clock.advance(time.Second)
	e.change("bug", store.IssueChange{Status: store.IssueResolved})
	e.clock.advance(time.Second)
	if res := e.send("bug", "1.0", ""); res.Regressed != 1 || res.Alerts != 1 {
		t.Fatalf("regression = %+v", res)
	}
	_, got = e.claim()
	if want := []string{"slack:regression:Error ev3"}; !slices.Equal(got, want) {
		t.Fatalf("regression alerts = %v, want %v", got, want)
	}
}

func TestAlertDelivery(t *testing.T) {
	e := newAlertEnv(t)
	c := e.channel("slack", store.ChannelSlack)
	e.rule(store.AlertRule{OnNewIssue: true, Enabled: true, ChannelIDs: []int64{c.ID}})
	e.send("bug", "", "")

	ds, _ := e.claim()
	if len(ds) != 1 {
		t.Fatalf("claimed %d", len(ds))
	}
	d := ds[0]
	if d.Attempts != 1 || d.Project.ID != e.project.ID || d.OrgSlug != e.org.Slug || d.Channel.URL != c.URL {
		t.Fatalf("delivery = %+v", d)
	}
	if again, _ := e.claim(); len(again) != 0 {
		t.Fatal("a claimed delivery was claimed again within its lease")
	}

	if err := e.s.RetryDelivery(t.Context(), d.ID, e.clock.now().Add(time.Minute), "timeout"); err != nil {
		t.Fatal(err)
	}
	if again, _ := e.claim(); len(again) != 0 {
		t.Fatal("a delivery was claimed before its retry time")
	}
	e.clock.advance(time.Minute)
	ds, _ = e.claim()
	if len(ds) != 1 || ds[0].Attempts != 2 {
		t.Fatalf("retried = %+v", ds)
	}
	if ch, _ := e.s.AlertChannel(t.Context(), e.org.ID, c.ID); ch.LastDelivery != nil {
		t.Fatalf("a pending delivery shows as the last one: %+v", ch.LastDelivery)
	}

	if err := e.s.FinishDelivery(t.Context(), d.ID, store.DeliveryFailed, "404 no_service"); err != nil {
		t.Fatal(err)
	}
	ch, _ := e.s.AlertChannel(t.Context(), e.org.ID, c.ID)
	if l := ch.LastDelivery; l == nil || l.Status != store.DeliveryFailed || l.Error != "404 no_service" || !l.At.Equal(e.clock.now()) {
		t.Fatalf("last delivery = %+v", l)
	}
	e.clock.advance(time.Minute)
	if again, _ := e.claim(); len(again) != 0 {
		t.Fatal("a finished delivery was claimed")
	}

	if n, err := e.s.PurgeDeliveries(t.Context(), e.clock.now().Add(-time.Hour)); n != 0 || err != nil {
		t.Fatalf("purge of recent = %d, %v", n, err)
	}
	if n, err := e.s.PurgeDeliveries(t.Context(), e.clock.now()); n != 1 || err != nil {
		t.Fatalf("purge = %d, %v", n, err)
	}
}

func TestSpikes(t *testing.T) {
	e := newAlertEnv(t)
	c := e.channel("pager", store.ChannelWebhook)
	quiet := e.channel("quiet", store.ChannelWebhook)
	e.s.SetSpikeCooldown(time.Hour)
	e.rule(store.AlertRule{OnSpike: true, SpikeEvents: 3, SpikeMinutes: 10, Enabled: true, ChannelIDs: []int64{c.ID}})
	e.rule(store.AlertRule{OnSpike: true, SpikeEvents: 2, SpikeMinutes: 10, Enabled: false, ChannelIDs: []int64{quiet.ID}})

	spikes := func() []store.Delivery {
		t.Helper()
		ds, _ := e.claim()
		for _, d := range ds {
			if err := e.s.FinishDelivery(t.Context(), d.ID, store.DeliverySent, ""); err != nil {
				t.Fatal(err)
			}
		}
		return ds
	}
	e.send("bug", "", "")
	e.clock.advance(time.Minute)
	if res := e.send("bug", "", ""); res.Alerts != 0 {
		t.Fatalf("two events spiked: %+v", res)
	}
	e.clock.advance(time.Minute)
	if res := e.send("bug", "", ""); res.Alerts != 1 {
		t.Fatalf("the third event in the window did not spike: %+v", res)
	}
	ds := spikes()
	if len(ds) != 1 || ds[0].Reason != store.AlertSpike || ds[0].SpikeEvents != 3 || ds[0].SpikeMinutes != 10 || ds[0].Channel.ID != c.ID {
		t.Fatalf("spike = %+v", ds)
	}

	for range 5 {
		e.clock.advance(time.Minute)
		if res := e.send("bug", "", ""); res.Alerts != 0 {
			t.Fatalf("spiked again within the cooldown: %+v", res)
		}
	}

	// After the cooldown, events spread wider than the window do not spike.
	e.clock.advance(time.Hour)
	for range 3 {
		e.clock.advance(6 * time.Minute)
		if res := e.send("bug", "", ""); res.Alerts != 0 {
			t.Fatalf("events 6 minutes apart spiked: %+v", res)
		}
	}
	// The last two of those and one more make three within ten minutes.
	e.clock.advance(time.Minute)
	if res := e.send("bug", "", ""); res.Alerts != 1 {
		t.Fatalf("a second spike after the cooldown was missed: %+v", res)
	}
	if ds := spikes(); len(ds) != 1 || ds[0].SpikeEvents != 3 {
		t.Fatalf("second spike = %+v", ds)
	}
}

func TestSpikeRuleScope(t *testing.T) {
	e := newAlertEnv(t)
	c := e.channel("pager", store.ChannelWebhook)
	worker, err := e.s.CreateProject(t.Context(), e.org.ID, "Worker", "go")
	if err != nil {
		t.Fatal(err)
	}
	r := e.rule(store.AlertRule{ProjectID: &worker.ID, OnSpike: true, SpikeEvents: 1, SpikeMinutes: 5, Enabled: true, ChannelIDs: []int64{c.ID}})
	if res := e.send("bug", "", ""); res.Alerts != 0 {
		t.Fatalf("a rule for Worker alerted on Shop: %+v", res)
	}
	got, _ := e.s.AlertRule(t.Context(), e.org.ID, r.ID)
	if !got.OnSpike || got.SpikeEvents != 1 || got.SpikeMinutes != 5 {
		t.Fatalf("stored rule = %+v", got)
	}
	got.OnSpike = false
	if err := e.s.UpdateAlertRule(t.Context(), got); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.s.AlertRule(t.Context(), e.org.ID, r.ID); got.OnSpike || got.SpikeEvents != 0 {
		t.Fatalf("a rule without spikes kept its settings: %+v", got)
	}
}

func TestSpikeSkipsMutedIssues(t *testing.T) {
	e := newAlertEnv(t)
	c := e.channel("pager", store.ChannelWebhook)
	e.rule(store.AlertRule{OnSpike: true, SpikeEvents: 2, SpikeMinutes: 10, Enabled: true, ChannelIDs: []int64{c.ID}})
	e.send("muted", "", "")
	e.change("muted", store.IssueChange{Status: store.IssueIgnored})
	if res := e.send("muted", "", ""); res.Alerts != 0 {
		t.Fatalf("an ignored issue spiked: %+v", res)
	}
	e.change("muted", store.IssueChange{Status: store.IssueUnresolved})
	if res := e.send("muted", "", ""); res.Alerts != 1 {
		t.Fatalf("an open issue did not spike: %+v", res)
	}
}
