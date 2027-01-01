package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/event"
	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/store"
	"github.com/traceletsh/tracelet/internal/uptime"
)

func (e *issueEnv) uptimeCheck(url string, maxPerProject int) (uptime.Check, error) {
	e.t.Helper()
	c := uptime.New(e.project.ID, url, e.clock.now())
	c.Name = "Shop"
	err := e.s.CreateUptimeCheck(e.t.Context(), &c, maxPerProject)
	return c, err
}

func (e *issueEnv) record(c uptime.Check, ok bool, duration time.Duration) store.UptimeRecorded {
	e.t.Helper()
	r := uptime.Result{At: e.clock.now(), OK: ok, StatusCode: 200, Duration: duration}
	if !ok {
		r.StatusCode, r.Reason, r.Detail = 503, uptime.ReasonStatus, "Responded 503; expected 200-299."
	}
	res, err := e.s.RecordUptimeResult(e.t.Context(), c.ID, r, 0)
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func (e *issueEnv) uptimeRow(id int64) store.UptimeRow {
	e.t.Helper()
	row, err := e.s.GetUptimeCheck(e.t.Context(), []int64{e.project.ID}, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return row
}

func TestUptimeChecks(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	c, err := e.uptimeCheck("https://shop.example.com/health", 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.uptimeCheck("https://shop.example.com/", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := e.uptimeCheck("https://shop.example.com/cart", 2); !errors.Is(err, store.ErrUptimeLimit) {
		t.Fatalf("third check: %v", err)
	}

	row := e.uptimeRow(c.ID)
	if row.Check.URL != c.URL || row.Check.FailureThreshold != 2 || row.State.State != monitor.Pending ||
		row.Check.Statuses.String() != "200-299" || row.State.NextRunAt != e.clock.now().UnixMilli() {
		t.Fatalf("row = %+v", row)
	}

	c.Name, c.Interval, c.BodyContains, c.Muted = "Shop health", 5*time.Minute, "ok", true
	if err := e.s.UpdateUptimeCheck(ctx, c); err != nil {
		t.Fatal(err)
	}
	if got := e.uptimeRow(c.ID).Check; got.Name != "Shop health" || got.Interval != 5*time.Minute || got.BodyContains != "ok" || !got.Muted {
		t.Fatalf("updated = %+v", got)
	}

	if _, err := e.s.GetUptimeCheck(ctx, []int64{e.project.ID + 1}, c.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("other project: %v", err)
	}
	if err := e.s.DeleteUptimeCheck(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.s.DeleteUptimeCheck(ctx, c.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
}

func TestClaimUptimeChecks(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	c, err := e.uptimeCheck("https://shop.example.com/health", 0)
	if err != nil {
		t.Fatal(err)
	}
	start := e.clock.now()
	claimed, err := e.s.ClaimUptimeChecks(ctx, 10)
	if err != nil || len(claimed) != 1 || claimed[0].ID != c.ID || claimed[0].URL != c.URL {
		t.Fatalf("claimed %+v, %v", claimed, err)
	}
	if again, err := e.s.ClaimUptimeChecks(ctx, 10); err != nil || len(again) != 0 {
		t.Fatalf("claimed twice: %+v, %v", again, err)
	}
	if next := e.uptimeRow(c.ID).State.NextRunAt; next != start.Add(time.Minute).UnixMilli() {
		t.Errorf("next run at %d, want a minute on", next)
	}

	// Long overdue, the check starts again within its interval rather than catching up.
	e.clock.advance(time.Hour)
	if claimed, _ := e.s.ClaimUptimeChecks(ctx, 10); len(claimed) != 1 {
		t.Fatalf("overdue claimed %d", len(claimed))
	}
	next := e.uptimeRow(c.ID).State.NextRunAt
	if now := e.clock.now().UnixMilli(); next <= now || next > now+time.Minute.Milliseconds() {
		t.Errorf("next run at %d, now %d", next, now)
	}

	c.Paused = true
	if err := e.s.UpdateUptimeCheck(ctx, c); err != nil {
		t.Fatal(err)
	}
	e.clock.advance(time.Hour)
	if claimed, _ := e.s.ClaimUptimeChecks(ctx, 10); len(claimed) != 0 {
		t.Errorf("paused check claimed")
	}
}

func TestRecordUptimeResult(t *testing.T) {
	e := newIssueEnv(t)
	ctx := t.Context()
	c, err := e.uptimeCheck("https://shop.example.com/health", 0)
	if err != nil {
		t.Fatal(err)
	}
	start := e.clock.now()

	if res := e.record(c, true, 100*time.Millisecond); res != (store.UptimeRecorded{}) {
		t.Errorf("first ok = %+v", res)
	}
	e.clock.advance(time.Minute)
	down := e.clock.now()
	if res := e.record(c, false, 200*time.Millisecond); res != (store.UptimeRecorded{}) {
		t.Errorf("one failure, under the threshold = %+v", res)
	}
	e.clock.advance(time.Minute)
	if res := e.record(c, false, 300*time.Millisecond); !res.Down || !res.Queued {
		t.Errorf("second failure = %+v", res)
	}
	e.clock.advance(time.Minute)
	if res := e.record(c, false, 300*time.Millisecond); res.Down || !res.Queued {
		t.Errorf("still down = %+v", res)
	}
	row := e.uptimeRow(c.ID)
	if row.State.State != monitor.Failing || row.State.Since.Int64 != down.UnixMilli() || row.State.Failures != 3 {
		t.Errorf("down state = %+v", row.State)
	}

	claimed, err := e.s.ClaimEvents(ctx, store.KindEvent, "test", 10, time.Minute)
	if err != nil || len(claimed) != 2 {
		t.Fatalf("queued %d events: %v", len(claimed), err)
	}
	ev, err := event.FromQueue(claimed[0].Payload, claimed[0].ProjectID, claimed[0].ReceivedAt)
	if err != nil || ev.Message != "Shop is down" || ev.Source != event.SourceUptime || ev.Tags["uptime.failure"] != "status" {
		t.Errorf("event = %+v, %v", ev, err)
	}

	e.clock.advance(time.Minute)
	up := e.clock.now()
	if res := e.record(c, true, 100*time.Millisecond); !res.Recovered {
		t.Errorf("recovery = %+v", res)
	}
	if st := e.uptimeRow(c.ID).State; st.State != monitor.Healthy || st.Since.Int64 != up.UnixMilli() {
		t.Errorf("recovered state = %+v", st)
	}

	downtimes, err := e.s.UptimeDowntimes(ctx, c.ID, start)
	if err != nil || len(downtimes) != 1 || downtimes[0].StartedAt != down.UnixMilli() ||
		downtimes[0].EndedAt.Int64 != up.UnixMilli() || downtimes[0].Reason != "status" {
		t.Errorf("downtimes = %+v, %v", downtimes, err)
	}

	counts, err := e.s.UptimeCounts(ctx, []int64{c.ID}, start)
	if got := counts[c.ID]; err != nil || got.Checks != 5 || got.Failures != 3 || got.DurationMS != 200 || got.AvgMS() != 100 {
		t.Errorf("counts = %+v, %v", got, err)
	}
	series, err := e.s.UptimeSeries(ctx, c.ID, start, 2*time.Minute)
	if err != nil || len(series) != 3 {
		t.Fatalf("series = %+v, %v", series, err)
	}
	var checks int64
	for _, b := range series {
		checks += b.Checks
	}
	if checks != 5 {
		t.Errorf("series counts %d checks", checks)
	}
	if hourly, err := e.s.UptimeSeries(ctx, c.ID, start, time.Hour); err != nil || len(hourly) != 1 || hourly[0].Failures != 3 {
		t.Errorf("hourly = %+v, %v", hourly, err)
	}

	failed, err := e.s.UptimeResults(ctx, c.ID, true, 0, 2)
	if err != nil || len(failed) != 2 || failed[0].OK || failed[0].StatusCode.Int64 != 503 {
		t.Fatalf("failed results = %+v, %v", failed, err)
	}
	rest, err := e.s.UptimeResults(ctx, c.ID, true, 2, 2)
	if err != nil || len(rest) != 1 || rest[0].CheckedAt != down.UnixMilli() {
		t.Errorf("second page = %+v, %v", rest, err)
	}
	if n, err := e.s.CountUptimeResults(ctx, c.ID, true); err != nil || n != 3 {
		t.Errorf("failures counted = %d, %v", n, err)
	}

	rows, err := e.s.ListUptimeChecks(ctx, store.UptimeFilter{ProjectIDs: []int64{e.project.ID}, Recent: 3})
	if err != nil || len(rows) != 1 || len(rows[0].Recent) != 3 || !rows[0].Recent[0].OK {
		t.Errorf("list = %+v, %v", rows, err)
	}
	if rows, _ := e.s.ListUptimeChecks(ctx, store.UptimeFilter{ProjectIDs: []int64{e.project.ID}, Environments: []string{"staging"}}); len(rows) != 0 {
		t.Errorf("staging list = %+v", rows)
	}

	e.clock.advance(2 * time.Hour)
	if n, err := e.s.PurgeUptime(ctx, e.clock.now().Add(-time.Hour)); err != nil || n != 6 {
		t.Errorf("purged %d: %v", n, err)
	}
	if counts, _ := e.s.UptimeCounts(ctx, []int64{c.ID}, start); counts[c.ID].Checks != 0 {
		t.Errorf("hours left after purge: %+v", counts)
	}
}

func TestMutedUptimeCheckRaisesNothing(t *testing.T) {
	e := newIssueEnv(t)
	c, err := e.uptimeCheck("https://shop.example.com/health", 0)
	if err != nil {
		t.Fatal(err)
	}
	c.Muted, c.FailureThreshold = true, 1
	if err := e.s.UpdateUptimeCheck(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if res := e.record(c, false, time.Second); !res.Down || res.Queued {
		t.Errorf("muted failure = %+v", res)
	}
	if n := e.queuedFailures(); n != 0 {
		t.Errorf("queued %d events", n)
	}
}
