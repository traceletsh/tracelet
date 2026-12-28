package api

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/store"
)

type fakePreviewer struct {
	err  error
	sent [][2]int64
}

func (f *fakePreviewer) Preview(_ context.Context, orgID, userID int64) error {
	f.sent = append(f.sent, [2]int64{orgID, userID})
	return f.err
}

func TestNotificationsAPI(t *testing.T) {
	e := newEnv(t)
	owner := e.setUp()
	member := e.joinViaInvite(owner, "default", "member@acme.test", store.RoleMember)
	const path = "/api/v1/organizations/default/notifications"

	var got notificationsJSON
	member.expect(http.StatusOK, "GET", path, nil).decode(t, &got)
	if !got.WeeklySummary {
		t.Fatal("weekly summaries should be on by default")
	}
	member.expect(http.StatusOK, "PATCH", path, map[string]bool{"weekly_summary": false}).decode(t, &got)
	if got.WeeklySummary {
		t.Fatal("turning the summary off did not stick")
	}
	owner.expect(http.StatusOK, "GET", path, nil).decode(t, &got)
	if !got.WeeklySummary {
		t.Fatal("one member's choice changed another's")
	}
	e.client().expect(http.StatusUnauthorized, "GET", path, nil)
	member.expect(http.StatusNotFound, "GET", "/api/v1/organizations/elsewhere/notifications", nil)

	var inst struct {
		WeeklySummary struct {
			Enabled bool   `json:"enabled"`
			Day     string `json:"day"`
			Hour    int    `json:"hour"`
		} `json:"weekly_summary"`
	}
	owner.expect(http.StatusOK, "GET", "/api/v1/instance", nil).decode(t, &inst)
	if inst.WeeklySummary.Enabled {
		t.Fatalf("instance = %+v", inst)
	}
	preview := path + "/weekly-summary/preview"
	if code := member.do("POST", preview, nil).errorCode(t); code != "email_disabled" {
		t.Fatalf("preview without email = %s", code)
	}

	previewer := &fakePreviewer{}
	e.api.summaries = previewer
	e.api.weeklySummary = WeeklySummary{Enabled: true, Day: time.Friday, Hour: 16}
	owner.expect(http.StatusOK, "GET", "/api/v1/instance", nil).decode(t, &inst)
	if !inst.WeeklySummary.Enabled || inst.WeeklySummary.Day != "friday" || inst.WeeklySummary.Hour != 16 {
		t.Fatalf("instance = %+v", inst)
	}
	var result struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	member.expect(http.StatusOK, "POST", preview, nil).decode(t, &result)
	if !result.OK || len(previewer.sent) != 1 || previewer.sent[0][1] != member.me().User.ID {
		t.Fatalf("preview = %+v, sent %v", result, previewer.sent)
	}
	previewer.err = errors.New("could not reach the mail server")
	member.expect(http.StatusOK, "POST", preview, nil).decode(t, &result)
	if result.OK || result.Error != "could not reach the mail server" {
		t.Fatalf("failed preview = %+v", result)
	}
}
