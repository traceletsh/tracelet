package digest

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/traceletsh/tracelet/internal/store"
	"github.com/traceletsh/tracelet/internal/uptime"
)

type UptimeStore interface {
	ClaimUptimeChecks(ctx context.Context, limit int) ([]uptime.Check, error)
	RecordUptimeResult(ctx context.Context, checkID int64, r uptime.Result, certWarning time.Duration) (store.UptimeRecorded, error)
}

// Uptime requests the URLs of checks as they come due, at most Workers at once, and records
// what it finds. Checks are claimed, so several instances can each run one.
type Uptime struct {
	Store   UptimeStore
	Checker interface {
		Run(ctx context.Context, c uptime.Check) uptime.Result
	}
	Workers      int
	PollInterval time.Duration
	// CertWarning is how long before its certificate expires a check warns about it.
	CertWarning time.Duration
	// Notify wakes the digester once a failure was queued as an event; AlertsQueued wakes the
	// alert sender once a recovery queued alerts.
	Notify       func()
	AlertsQueued func()
	Logger       *slog.Logger
}

func (u *Uptime) Run(ctx context.Context) {
	slots := make(chan struct{}, u.Workers)
	var running sync.WaitGroup
	defer running.Wait()
	tick := time.NewTicker(u.PollInterval)
	defer tick.Stop()
	for {
		if free := u.Workers - len(slots); free > 0 {
			checks, err := u.Store.ClaimUptimeChecks(ctx, free)
			if err != nil && ctx.Err() == nil {
				u.Logger.ErrorContext(ctx, "claiming uptime checks failed", slog.Any("error", err))
			}
			for _, c := range checks {
				slots <- struct{}{}
				running.Go(func() {
					defer func() { <-slots }()
					u.check(ctx, c)
				})
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (u *Uptime) check(ctx context.Context, c uptime.Check) {
	r := u.Checker.Run(ctx, c)
	if ctx.Err() != nil {
		// Shutting down cut the request short; it says nothing about the URL.
		return
	}
	res, err := u.Store.RecordUptimeResult(context.WithoutCancel(ctx), c.ID, r, u.CertWarning)
	if err != nil {
		u.Logger.ErrorContext(ctx, "recording an uptime result failed", slog.Int64("check_id", c.ID), slog.Any("error", err))
		return
	}
	if res.Queued && u.Notify != nil {
		u.Notify()
	}
	if res.Alerts > 0 && u.AlertsQueued != nil {
		u.AlertsQueued()
	}
	switch {
	case res.Down:
		u.Logger.InfoContext(ctx, "uptime check down", slog.Int64("check_id", c.ID), slog.String("reason", string(r.Reason)))
	case res.Recovered:
		u.Logger.InfoContext(ctx, "uptime check recovered", slog.Int64("check_id", c.ID))
	}
}
