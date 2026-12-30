package digest

import (
	"context"
	"log/slog"
	"time"

	"github.com/traceletsh/tracelet/internal/monitor"
	"github.com/traceletsh/tracelet/internal/store"
)

type MonitorStore interface {
	RecordCheckIn(ctx context.Context, projectID int64, c monitor.CheckIn, latest bool, maxPerProject int) (store.CheckInResult, error)
	DetectFailures(ctx context.Context, limit int) (store.DetectResult, error)
}

// detectBatch bounds the runs one pass records, so a long outage is caught up over passes.
const detectBatch = 500

// Monitors records cron check-ins and, on an interval, the runs that were missed or never
// finished. Failures are queued as events, which it wakes the digester for.
type Monitors struct {
	Store         MonitorStore
	Interval      time.Duration
	MaxPerProject int
	// Notify wakes the digester once failures were queued.
	Notify func()
	Logger *slog.Logger
}

func (m *Monitors) CheckIn(ctx context.Context, projectID int64, c monitor.CheckIn, latest bool) (string, error) {
	res, err := m.Store.RecordCheckIn(ctx, projectID, c, latest, m.MaxPerProject)
	if err == nil && res.Queued && m.Notify != nil {
		m.Notify()
	}
	return res.ID, err
}

func (m *Monitors) Run(ctx context.Context) {
	t := time.NewTicker(m.Interval)
	defer t.Stop()
	for {
		m.DetectOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// DetectOnce runs one pass and logs what it found.
func (m *Monitors) DetectOnce(ctx context.Context) {
	res, err := m.Store.DetectFailures(ctx, detectBatch)
	if err != nil {
		if ctx.Err() == nil {
			m.Logger.ErrorContext(ctx, "detecting cron failures failed", slog.Any("error", err))
		}
		return
	}
	if res.Queued && m.Notify != nil {
		m.Notify()
	}
	if res.Missed > 0 || res.TimedOut > 0 {
		m.Logger.InfoContext(ctx, "cron runs failed", slog.Int("missed", res.Missed), slog.Int("timed_out", res.TimedOut))
	}
}
