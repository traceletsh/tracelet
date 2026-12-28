package notify

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tracelet-sh/tracelet/internal/config"
	"github.com/tracelet-sh/tracelet/internal/store"
)

type SummaryStore interface {
	PlanWeeklySummaries(ctx context.Context, weekEnd time.Time) (int64, error)
	ClaimWeeklySummaries(ctx context.Context, limit int, lease time.Duration) ([]store.SummaryJob, error)
	FinishWeeklySummary(ctx context.Context, id int64, status store.SummaryStatus, reason string) error
	RetryWeeklySummary(ctx context.Context, id int64, retryAt time.Time, reason string) error
	Member(ctx context.Context, orgID, userID int64) (store.Member, error)
	WeeklySummary(ctx context.Context, orgID, userID int64) (bool, error)
	OrganizationName(ctx context.Context, orgID int64) (slug, name string, err error)
	SummaryProjects(ctx context.Context, orgID, userID int64) ([]store.Project, error)
	WeekStats(ctx context.Context, projects []store.Project, end time.Time) (store.WeekStats, error)
	AssignedIssues(ctx context.Context, projects []store.Project, userID int64, end time.Time) ([]store.SummaryIssue, int64, error)
}

type SummaryOptions struct {
	Store  SummaryStore
	Config config.WeeklySummary
	// Alerts sets the batch size, lease, timeout and retries, which summaries share with alerts.
	Alerts    config.Alerts
	PublicURL *url.URL
	Logger    *slog.Logger
	Mailer    Mailer
}

// Summarizer sends each member the weekly summary of their organization once the week ends.
// Summaries are planned in the database and claimed with a lease, like alerts, so any number of
// servers can run one and each member still gets one email a week.
type Summarizer struct {
	SummaryOptions
	now func() time.Time
}

func NewSummarizer(o SummaryOptions) *Summarizer {
	return &Summarizer{SummaryOptions: o, now: time.Now}
}

// lateLimit is how long after a week ends its summary is still planned: a server down for longer
// skips the week rather than sending old news.
const lateLimit = 24 * time.Hour

func (s *Summarizer) Run(ctx context.Context) {
	tick := time.NewTicker(s.Config.PollInterval)
	defer tick.Stop()
	for {
		if _, err := s.RunOnce(ctx); err != nil && ctx.Err() == nil {
			s.Logger.Error("send weekly summaries", slog.Any("error", err))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// RunOnce plans the week that just ended, if it is due, then sends what is due and returns how
// many summaries it handled.
func (s *Summarizer) RunOnce(ctx context.Context) (int, error) {
	now := s.now()
	end := WeekEnd(now, s.Config.Day, s.Config.Hour)
	if now.Sub(end) < lateLimit {
		if _, err := s.Store.PlanWeeklySummaries(ctx, end); err != nil {
			return 0, err
		}
	}
	// Members who see the same projects share their organization's numbers.
	stats := map[string]store.WeekStats{}
	total := 0
	for {
		batch, err := s.Store.ClaimWeeklySummaries(ctx, s.Alerts.BatchSize, s.Alerts.Lease)
		if err != nil || len(batch) == 0 {
			return total, err
		}
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.Alerts.Lease)
		var errs []error
		for _, j := range batch {
			errs = append(errs, s.deliver(work, j, stats))
		}
		cancel()
		total += len(batch)
		if err := errors.Join(errs...); err != nil || ctx.Err() != nil {
			return total, err
		}
	}
}

func (s *Summarizer) deliver(ctx context.Context, j store.SummaryJob, cache map[string]store.WeekStats) error {
	log := s.Logger.With(slog.Int64("organization_id", j.OrganizationID), slog.Int64("user_id", j.UserID))
	sum, skip, err := s.build(ctx, j.OrganizationID, j.UserID, j.WeekEnd, cache, true)
	if err == nil && skip != "" {
		log.Debug("weekly summary skipped", slog.String("reason", skip))
		return s.Store.FinishWeeklySummary(ctx, j.ID, store.SummarySkipped, skip)
	}
	if err == nil {
		err = s.send(ctx, sum)
	}
	switch {
	case err == nil:
		log.Debug("weekly summary sent")
		return s.Store.FinishWeeklySummary(ctx, j.ID, store.SummarySent, "")
	case isPermanent(err) || j.Attempts >= s.Alerts.MaxAttempts:
		log.Warn("weekly summary could not be sent and was given up", slog.Int("attempts", j.Attempts), slog.Any("error", err))
		return s.Store.FinishWeeklySummary(ctx, j.ID, store.SummaryFailed, err.Error())
	default:
		delay := s.Alerts.RetryDelay << min(j.Attempts-1, 20)
		log.Info("weekly summary could not be sent; trying again", slog.Duration("in", delay), slog.Any("error", err))
		return s.Store.RetryWeeklySummary(ctx, j.ID, s.now().Add(delay), err.Error())
	}
}

// Preview sends the member the summary of the last week that ended, at once, even when they
// turned summaries off or nothing happened.
func (s *Summarizer) Preview(ctx context.Context, orgID, userID int64) error {
	sum, _, err := s.build(ctx, orgID, userID, WeekEnd(s.now(), s.Config.Day, s.Config.Hour), map[string]store.WeekStats{}, false)
	if err != nil {
		return err
	}
	return s.send(ctx, sum)
}

// build gathers a member's summary, or says why there is none to send when scheduled is set.
func (s *Summarizer) build(ctx context.Context, orgID, userID int64, end time.Time, cache map[string]store.WeekStats, scheduled bool) (Summary, string, error) {
	member, err := s.Store.Member(ctx, orgID, userID)
	if errors.Is(err, store.ErrNotFound) {
		return Summary{}, "no longer a member", nil
	}
	if err != nil {
		return Summary{}, "", err
	}
	if scheduled {
		on, err := s.Store.WeeklySummary(ctx, orgID, userID)
		if err != nil {
			return Summary{}, "", err
		}
		if !on {
			return Summary{}, "turned off", nil
		}
	}
	sum := Summary{Member: member, PublicURL: s.PublicURL}
	if sum.OrgSlug, sum.OrgName, err = s.Store.OrganizationName(ctx, orgID); err != nil {
		return Summary{}, "", err
	}
	projects, err := s.Store.SummaryProjects(ctx, orgID, userID)
	if err != nil {
		return Summary{}, "", err
	}
	key := strconv.FormatInt(end.UnixMilli(), 10)
	for _, p := range projects {
		key += "," + strconv.FormatInt(p.ID, 10)
	}
	stats, ok := cache[key]
	if !ok {
		if stats, err = s.Store.WeekStats(ctx, projects, end); err != nil {
			return Summary{}, "", err
		}
		cache[key] = stats
	}
	sum.Week = stats
	if sum.Assigned, sum.AssignedTotal, err = s.Store.AssignedIssues(ctx, projects, userID, end); err != nil {
		return Summary{}, "", err
	}
	if scheduled && stats.Quiet() && sum.AssignedTotal == 0 {
		return Summary{}, "quiet week", nil
	}
	return sum, "", nil
}

func (s *Summarizer) send(ctx context.Context, sum Summary) error {
	if s.Mailer == nil {
		return permanent(errNoEmail)
	}
	subject, text, html, err := sum.email()
	if err != nil {
		return permanent(err)
	}
	return s.Mailer.Send(ctx, []string{sum.Member.Email}, subject, text, html)
}

// WeekEnd is the last time at or before now when a week ended: day at hour, in UTC.
func WeekEnd(now time.Time, day time.Weekday, hour int) time.Time {
	now = now.UTC()
	t := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, time.UTC)
	t = t.AddDate(0, 0, -((int(t.Weekday()) - int(day) + 7) % 7))
	if t.After(now) {
		t = t.AddDate(0, 0, -7)
	}
	return t
}

// Summary is everything one member's weekly summary says.
type Summary struct {
	Member        store.Member
	OrgSlug       string
	OrgName       string
	PublicURL     *url.URL
	Week          store.WeekStats
	Assigned      []store.SummaryIssue
	AssignedTotal int64
}

// weekLabel reads like "Dec 21 – 27" or "Nov 30 – Dec 6": the seven days the week starts on.
// When summaries go out after midnight the week runs into the morning of the eighth, which
// readers would not count as part of it.
func weekLabel(start, end time.Time) string {
	last := end.AddDate(0, 0, -1)
	if start.Month() == last.Month() {
		return start.Format("Jan 2") + " – " + last.Format("2")
	}
	return start.Format("Jan 2") + " – " + last.Format("Jan 2")
}

// change reads like "up 32% from the week before".
func change(now, before int64) string {
	switch {
	case before == 0:
		return ""
	case now == before:
		return "the same as the week before"
	case now > before:
		return "up " + percent(now-before, before) + " from the week before"
	default:
		return "down " + percent(before-now, before) + " from the week before"
	}
}

func percent(part, whole int64) string {
	p := (part*100 + whole/2) / whole
	switch {
	case p == 0:
		return "less than 1%"
	case p == 100 && part < whole:
		// Rounding must not say every event is gone while some are left.
		p = 99
	}
	return number(p) + "%"
}

// number writes n with thousands separators, like 12,480.
func number(n int64) string {
	s := strconv.FormatInt(n, 10)
	if n < 0 {
		return "-" + number(-n)
	}
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func count(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return number(n) + " " + many
}

// sparkline draws a week of daily counts with block characters, like ▁▂▅█▃▁▁.
func sparkline(daily [7]int64) string {
	const bars = "▁▂▃▄▅▆▇█"
	levels := []rune(bars)
	var top int64
	for _, n := range daily {
		top = max(top, n)
	}
	var b strings.Builder
	for _, n := range daily {
		i := 0
		if top > 0 && n > 0 {
			i = max(1, int((n*int64(len(levels)-1)+top/2)/top))
		}
		b.WriteRune(levels[i])
	}
	return b.String()
}
