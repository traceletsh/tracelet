package digest

import (
	"context"
	"log/slog"
	"time"
)

type WakeStore interface {
	WakeSnoozed(ctx context.Context) (int64, error)
}

// Waker brings back ignored issues once their snooze time has passed. Snoozes that end after a
// number of events or users end as those events are saved. Running it on several instances at
// once is harmless.
type Waker struct {
	Store    WakeStore
	Interval time.Duration
	Logger   *slog.Logger
}

func (w *Waker) Run(ctx context.Context) {
	tick := time.NewTicker(w.Interval)
	defer tick.Stop()
	for {
		w.RunOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (w *Waker) RunOnce(ctx context.Context) {
	n, err := w.Store.WakeSnoozed(ctx)
	if err != nil && ctx.Err() == nil {
		w.Logger.Error("wake snoozed issues", slog.Any("error", err))
	}
	if n > 0 {
		w.Logger.Info("snoozed issues are back", slog.Int64("issues", n))
	}
}
