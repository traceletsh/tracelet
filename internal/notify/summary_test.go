package notify

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/config"
	"github.com/tracelet-sh/tracelet/internal/store"
)

func TestWeekEnd(t *testing.T) {
	for now, want := range map[string]string{
		"2026-12-28T09:00:00Z":      "2026-12-28T09:00:00Z", // the moment it ends
		"2026-12-28T08:59:00Z":      "2026-12-21T09:00:00Z",
		"2026-12-31T15:00:00Z":      "2026-12-28T09:00:00Z",
		"2027-01-03T23:00:00Z":      "2026-12-28T09:00:00Z",
		"2026-12-28T10:00:00+05:00": "2026-12-21T09:00:00Z", // 05:00 in UTC
	} {
		at, _ := time.Parse(time.RFC3339, now)
		if got := WeekEnd(at, time.Monday, 9).Format(time.RFC3339); got != want {
			t.Errorf("WeekEnd(%s) = %s, want %s", now, got, want)
		}
	}
}

func TestSummaryFormatting(t *testing.T) {
	if got := sparkline([7]int64{0, 1, 2, 8, 4, 0, 0}); got != "▁▂▃█▅▁▁" {
		t.Errorf("sparkline = %q", got)
	}
	if got := sparkline([7]int64{}); got != "▁▁▁▁▁▁▁" {
		t.Errorf("empty sparkline = %q", got)
	}
	for n, want := range map[int64]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567"} {
		if got := number(n); got != want {
			t.Errorf("number(%d) = %q", n, got)
		}
	}
	for _, c := range []struct {
		now, before int64
		want        string
	}{
		{132, 100, "up 32% from the week before"},
		{50, 100, "down 50% from the week before"},
		{100, 100, "the same as the week before"},
		{1001, 1000000, "down 99% from the week before"},
		{1000001, 1000000, "up less than 1% from the week before"},
		{10, 0, ""},
	} {
		if got := change(c.now, c.before); got != c.want {
			t.Errorf("change(%d, %d) = %q, want %q", c.now, c.before, got, c.want)
		}
	}
	end := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	if got := weekLabel(end.AddDate(0, 0, -7), end); got != "Dec 21 – 27" {
		t.Errorf("weekLabel = %q", got)
	}
	end = time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	if got := weekLabel(end.AddDate(0, 0, -7), end); got != "Nov 30 – Dec 6" {
		t.Errorf("weekLabel across months = %q", got)
	}
}

var summaryEnd = time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)

func testWeek() store.WeekStats {
	issue := func(id, number, events int64, title string) store.SummaryIssue {
		return store.SummaryIssue{ID: id, Project: testProject, Number: number, Title: title, Status: store.IssueUnresolved,
			Events: events, Daily: [7]int64{0, 0, events, 0, 0, 0, 0}}
	}
	open := issue(42, 3, 120, "TimeoutError: <gateway> & retry")
	open.New = true
	return store.WeekStats{
		Start: summaryEnd.AddDate(0, 0, -7), End: summaryEnd,
		Events: 1320, PrevEvents: 1000, NewIssues: 3, Regressions: 1, Resolved: 2,
		Projects: []store.ProjectWeek{
			{Project: testProject, Events: 1300, PrevEvents: 1000, NewIssues: 3},
			{Project: store.Project{ID: 8, Slug: "web", Name: "Web"}, Events: 20},
		},
		Top:       []store.SummaryIssue{open, issue(43, 4, 80, "KeyError: 'sku'")},
		Open:      []store.SummaryIssue{open},
		OpenTotal: 7,
	}
}

func TestSummaryEmail(t *testing.T) {
	u, _ := url.Parse("https://tracelet.example.com")
	sum := Summary{
		Member: store.Member{UserID: 1, Email: "sam@example.com", Name: "Sam"}, OrgSlug: "acme", OrgName: "Acme", PublicURL: u,
		Week:     testWeek(),
		Assigned: []store.SummaryIssue{{ID: 50, Project: testProject, Number: 9, Title: "Mine", Events: 0}}, AssignedTotal: 1,
	}
	subject, text, html, err := sum.email()
	if err != nil {
		t.Fatal(err)
	}
	if subject != "[Acme] Weekly summary for Dec 21 – 27" {
		t.Errorf("subject = %q", subject)
	}
	for _, want := range []string{
		"1,320 events, up 32% from the week before",
		"3 new issues · 1 regression · 2 issues resolved",
		"Still open from this week (7)\n  SHOP-3  TimeoutError: <gateway> & retry  ▁▁█▁▁▁▁  120 events  new\n  https://tracelet.example.com/o/acme/issues/42\n  and 6 more: https://tracelet.example.com/o/acme/issues?period=7d&sort=events\n",
		"See the week's issues: https://tracelet.example.com/o/acme/issues?period=7d&sort=events",
		"Busiest issues\n  SHOP-4  KeyError: 'sku'",
		"Assigned to you\n  SHOP-9  Mine  ▁▁▁▁▁▁▁  0 events",
		"Projects\n  Shop: 1,300 events (up 30%) · 3 new issues\n  Web: 20 events",
		"Turn it off: https://tracelet.example.com/o/acme/settings/notifications",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if strings.Count(text, "SHOP-3") != 1 {
		t.Errorf("an open issue is listed again among the busiest:\n%s", text)
	}
	if !strings.Contains(html, "TimeoutError: &lt;gateway&gt; &amp; retry") || strings.Contains(html, "<gateway>") {
		t.Error("the HTML does not escape issue titles")
	}
	if !strings.Contains(html, `name="viewport"`) || !strings.Contains(html, `href="https://tracelet.example.com/o/acme/issues?period=7d&amp;sort=events"`) {
		t.Error("the HTML does not fit phone screens or link to the week's issues")
	}
	if !strings.Contains(html, "height:16px") || !strings.Contains(html, "Assigned to you") {
		t.Errorf("html:\n%s", html)
	}
}

type fakeSummaryStore struct {
	planned  []time.Time
	jobs     []store.SummaryJob
	finished map[int64]store.SummaryStatus
	reasons  map[int64]string
	retried  map[int64]time.Time
	members  map[int64]store.Member
	off      map[int64]bool
	week     store.WeekStats
	assigned map[int64]int64
	stats    int
}

func (f *fakeSummaryStore) PlanWeeklySummaries(_ context.Context, end time.Time) (int64, error) {
	f.planned = append(f.planned, end)
	return 0, nil
}

func (f *fakeSummaryStore) ClaimWeeklySummaries(_ context.Context, limit int, _ time.Duration) ([]store.SummaryJob, error) {
	n := min(limit, len(f.jobs))
	out := f.jobs[:n]
	f.jobs = f.jobs[n:]
	return out, nil
}

func (f *fakeSummaryStore) FinishWeeklySummary(_ context.Context, id int64, status store.SummaryStatus, reason string) error {
	f.finished[id], f.reasons[id] = status, reason
	return nil
}

func (f *fakeSummaryStore) RetryWeeklySummary(_ context.Context, id int64, at time.Time, reason string) error {
	f.retried[id], f.reasons[id] = at, reason
	return nil
}

func (f *fakeSummaryStore) Member(_ context.Context, _, userID int64) (store.Member, error) {
	m, ok := f.members[userID]
	if !ok {
		return store.Member{}, store.ErrNotFound
	}
	return m, nil
}

func (f *fakeSummaryStore) WeeklySummary(_ context.Context, _, userID int64) (bool, error) {
	return !f.off[userID], nil
}

func (f *fakeSummaryStore) OrganizationName(context.Context, int64) (string, string, error) {
	return "acme", "Acme", nil
}

func (f *fakeSummaryStore) SummaryProjects(context.Context, int64, int64) ([]store.Project, error) {
	return []store.Project{testProject}, nil
}

func (f *fakeSummaryStore) WeekStats(context.Context, []store.Project, time.Time) (store.WeekStats, error) {
	f.stats++
	return f.week, nil
}

func (f *fakeSummaryStore) AssignedIssues(_ context.Context, _ []store.Project, userID int64, _ time.Time) ([]store.SummaryIssue, int64, error) {
	n := f.assigned[userID]
	if n == 0 {
		return nil, 0, nil
	}
	return []store.SummaryIssue{{ID: 9, Project: testProject, Number: 9, Title: "Mine"}}, n, nil
}

type fakeMailer struct {
	sent []string
	err  map[string]error
}

func (m *fakeMailer) Send(_ context.Context, to []string, subject, _, _ string) error {
	if err := m.err[to[0]]; err != nil {
		return err
	}
	m.sent = append(m.sent, to[0]+": "+subject)
	return nil
}

func newTestSummarizer(t *testing.T, now time.Time, fs *fakeSummaryStore) (*Summarizer, *fakeMailer) {
	t.Helper()
	u, _ := url.Parse("https://tracelet.example.com")
	m := &fakeMailer{err: map[string]error{}}
	s := NewSummarizer(SummaryOptions{
		Store:     fs,
		Config:    config.WeeklySummary{Enabled: true, Day: time.Monday, Hour: 9, PollInterval: time.Minute},
		Alerts:    config.Alerts{BatchSize: 2, Lease: time.Minute, MaxAttempts: 3, RetryDelay: time.Minute},
		PublicURL: u,
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Mailer:    m,
	})
	s.now = func() time.Time { return now }
	if fs.finished == nil {
		fs.finished, fs.reasons, fs.retried = map[int64]store.SummaryStatus{}, map[int64]string{}, map[int64]time.Time{}
	}
	return s, m
}

func TestSummarizer(t *testing.T) {
	member := func(id int64, email string) store.Member { return store.Member{UserID: id, Email: email} }
	job := func(id, user int64, attempts int) store.SummaryJob {
		return store.SummaryJob{ID: id, OrganizationID: 1, UserID: user, WeekEnd: summaryEnd, Attempts: attempts}
	}
	fs := &fakeSummaryStore{
		jobs: []store.SummaryJob{job(1, 1, 1), job(2, 2, 1), job(3, 3, 1), job(4, 4, 1), job(5, 5, 3)},
		members: map[int64]store.Member{
			1: member(1, "sam@example.com"), 2: member(2, "off@example.com"), 4: member(4, "busy@example.com"),
			5: member(5, "busy@example.com"),
		},
		off:  map[int64]bool{2: true},
		week: testWeek(),
	}
	s, m := newTestSummarizer(t, summaryEnd.Add(time.Hour), fs)
	m.err["busy@example.com"] = errors.New("the mail server answered 451 try later")
	n, err := s.RunOnce(t.Context())
	if err != nil || n != 5 {
		t.Fatalf("RunOnce = %d, %v", n, err)
	}
	if len(fs.planned) != 1 || !fs.planned[0].Equal(summaryEnd) {
		t.Errorf("planned = %v", fs.planned)
	}
	if len(m.sent) != 1 || m.sent[0] != "sam@example.com: [Acme] Weekly summary for Dec 21 – 27" {
		t.Errorf("sent = %v", m.sent)
	}
	if fs.finished[1] != store.SummarySent || fs.finished[2] != store.SummarySkipped || fs.reasons[2] != "turned off" ||
		fs.finished[3] != store.SummarySkipped || fs.reasons[3] != "no longer a member" {
		t.Errorf("finished = %v %v", fs.finished, fs.reasons)
	}
	if _, ok := fs.retried[4]; !ok || fs.finished[5] != store.SummaryFailed {
		t.Errorf("a failed send is retried until the last attempt: retried %v, finished %v", fs.retried, fs.finished)
	}
	if fs.stats != 1 {
		t.Errorf("the week was counted %d times for members who see the same projects", fs.stats)
	}

	// A quiet week goes only to members with issues assigned to them.
	fs = &fakeSummaryStore{
		jobs:     []store.SummaryJob{job(1, 1, 1), job(2, 2, 1)},
		members:  map[int64]store.Member{1: member(1, "sam@example.com"), 2: member(2, "kim@example.com")},
		assigned: map[int64]int64{2: 1},
		week:     store.WeekStats{Start: summaryEnd.AddDate(0, 0, -7), End: summaryEnd},
	}
	s, m = newTestSummarizer(t, summaryEnd.Add(2*lateLimit), fs)
	if _, err := s.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(fs.planned) != 0 {
		t.Error("a week more than a day old was planned")
	}
	if fs.reasons[1] != "quiet week" || len(m.sent) != 1 || !strings.HasPrefix(m.sent[0], "kim@") {
		t.Errorf("quiet week: %v, sent %v", fs.reasons, m.sent)
	}

	// A preview goes out even when the member turned summaries off and nothing happened.
	fs.off = map[int64]bool{1: true}
	if err := s.Preview(t.Context(), 1, 1); err != nil || len(m.sent) != 2 || !strings.HasPrefix(m.sent[1], "sam@") {
		t.Errorf("preview: %v, sent %v", err, m.sent)
	}
	s.Mailer = nil
	if err := s.Preview(t.Context(), 1, 1); !isPermanent(err) {
		t.Errorf("preview without a mailer = %v", err)
	}
}
