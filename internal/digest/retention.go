package digest

import (
	"context"
	"log/slog"
	"time"

	"github.com/traceletsh/tracelet/internal/config"
	"github.com/traceletsh/tracelet/internal/store"
)

type RetentionStore interface {
	ApplyRetention(ctx context.Context, defaultDays, maxPerIssue int) (store.RetentionResult, error)
	PurgeFailedEvents(ctx context.Context, before time.Time) (int64, error)
	PurgeDeliveries(ctx context.Context, before time.Time) (int64, error)
	PurgeWeeklySummaries(ctx context.Context, before time.Time) (int64, error)
	PruneHealthSessions(ctx context.Context, before time.Time) (int64, error)
	PurgeUptime(ctx context.Context, before time.Time) (int64, error)
}

type Cleaner interface {
	Clean(ctx context.Context) error
}

// Janitor deletes stored data past its retention, once at start and then periodically. Running
// it on several instances at once is harmless: each delete only removes what is still there.
type Janitor struct {
	Store RetentionStore
	// Traces and Logs keep spans and log records.
	Traces    store.TraceStore
	Logs      store.LogStore
	Retention config.Retention
	// Errors is how long error events are kept in organizations that do not set their own.
	Errors config.Errors
	// TraceRetentionDays is how long spans are kept in organizations that do not set their own.
	TraceRetentionDays int
	// LogRetentionDays is how long log records are kept in organizations that do not set their own.
	LogRetentionDays int
	FailedRetention  time.Duration
	// AlertRetention is how long sent and failed alerts, and the record of weekly summaries, are
	// kept.
	AlertRetention time.Duration
	// SessionTTL is how long sessions are remembered after their last report.
	SessionTTL time.Duration
	// UptimeRetention is how long uptime check results are kept.
	UptimeRetention time.Duration
	// SourceMaps, if set, deletes uploads no longer used.
	SourceMaps Cleaner
	Logger     *slog.Logger
	now        func() time.Time
}

func (j *Janitor) Run(ctx context.Context) {
	tick := time.NewTicker(j.Retention.Interval)
	defer tick.Stop()
	for {
		j.RunOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (j *Janitor) RunOnce(ctx context.Context) {
	now := time.Now
	if j.now != nil {
		now = j.now
	}
	res, err := j.Store.ApplyRetention(ctx, j.Errors.RetentionDays, j.Errors.MaxEventsPerIssue)
	if err != nil && ctx.Err() == nil {
		j.Logger.Error("delete expired events", slog.Any("error", err))
	}
	spans, err := j.Traces.ApplyTraceRetention(ctx, j.TraceRetentionDays)
	if err != nil && ctx.Err() == nil {
		j.Logger.Error("delete expired spans", slog.Any("error", err))
	}
	records, err := j.Logs.ApplyLogRetention(ctx, j.LogRetentionDays)
	if err != nil && ctx.Err() == nil {
		j.Logger.Error("delete expired logs", slog.Any("error", err))
	}
	failed, err := j.Store.PurgeFailedEvents(ctx, now().Add(-j.FailedRetention))
	if err != nil && ctx.Err() == nil {
		j.Logger.Error("delete expired failed events", slog.Any("error", err))
	}
	alerts, err := j.Store.PurgeDeliveries(ctx, now().Add(-j.AlertRetention))
	if err != nil && ctx.Err() == nil {
		j.Logger.Error("delete old alerts", slog.Any("error", err))
	}
	summaries, err := j.Store.PurgeWeeklySummaries(ctx, now().Add(-j.AlertRetention))
	if err != nil && ctx.Err() == nil {
		j.Logger.Error("delete old weekly summaries", slog.Any("error", err))
	}
	sessions, err := j.Store.PruneHealthSessions(ctx, now().Add(-j.SessionTTL))
	if err != nil && ctx.Err() == nil {
		j.Logger.Error("forget finished sessions", slog.Any("error", err))
	}
	uptime, err := j.Store.PurgeUptime(ctx, now().Add(-j.UptimeRetention))
	if err != nil && ctx.Err() == nil {
		j.Logger.Error("delete old uptime results", slog.Any("error", err))
	}
	if j.SourceMaps != nil {
		if err := j.SourceMaps.Clean(ctx); err != nil && ctx.Err() == nil {
			j.Logger.Error("delete unused source maps", slog.Any("error", err))
		}
	}
	if res.Events > 0 || res.Issues > 0 || res.CheckIns > 0 || res.Health > 0 || spans > 0 || records > 0 || failed > 0 || alerts > 0 || summaries > 0 || sessions > 0 || uptime > 0 {
		j.Logger.Info("deleted expired data", slog.Int64("events", res.Events), slog.Int64("issues", res.Issues), slog.Int64("check_ins", res.CheckIns),
			slog.Int64("health", res.Health), slog.Int64("sessions", sessions),
			slog.Int64("spans", spans), slog.Int64("logs", records), slog.Int64("failed_events", failed), slog.Int64("alerts", alerts), slog.Int64("weekly_summaries", summaries),
			slog.Int64("uptime_results", uptime))
	}
}
