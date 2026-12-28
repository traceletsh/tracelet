// Package digest turns queued events into issues: workers claim batches from the queue, decode
// each payload into an event, group it, and store it with its issue.
package digest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/tracelet-sh/tracelet/internal/config"
	"github.com/tracelet-sh/tracelet/internal/db"
	"github.com/tracelet-sh/tracelet/internal/event"
	"github.com/tracelet-sh/tracelet/internal/grouping"
	"github.com/tracelet-sh/tracelet/internal/store"
)

type Store interface {
	ClaimEvents(ctx context.Context, kind, owner string, limit int, lease time.Duration) ([]store.ClaimedEvent, error)
	SaveEvents(ctx context.Context, events []store.NewEvent) (store.SaveResult, error)
	RetryEvent(ctx context.Context, id int64, retryAt time.Time, reason string) error
	PostponeEvents(ctx context.Context, ids []int64, retryAt time.Time, reason string) error
	FailEvent(ctx context.Context, id int64, reason string) error
}

// Decoder converts a queued payload of one kind into an event.
type Decoder func(payload []byte, projectID int64, received time.Time) (*event.Event, error)

type Options struct {
	Store Store
	// Decoders maps each queue kind this digester handles to its decoder.
	Decoders map[string]Decoder
	Config   config.Digest
	Logger   *slog.Logger
	// AlertsQueued is called after saved events queued alerts.
	AlertsQueued func()
}

type Digester struct {
	Options
	owner string
	kinds []string
	wake  chan struct{}
	now   func() time.Time
}

func New(o Options) *Digester {
	return &Digester{
		Options: o,
		owner:   ownerID(),
		kinds:   slices.Sorted(maps.Keys(o.Decoders)),
		wake:    make(chan struct{}, 1),
		now:     time.Now,
	}
}

// ownerID names this process in claimed rows, which helps tell workers apart when debugging.
func ownerID() string {
	host, _ := os.Hostname()
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s:%d:%s", host, os.Getpid(), hex.EncodeToString(b[:]))
}

// Notify wakes idle workers because new events were queued. It never blocks.
func (d *Digester) Notify() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

// Run processes the queue with the configured number of workers until ctx ends. A batch in
// progress is finished before Run returns, so its events are not processed twice.
func (d *Digester) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for range d.Config.Workers {
		wg.Go(func() { d.work(ctx) })
	}
	wg.Wait()
}

func (d *Digester) work(ctx context.Context) {
	poll := time.NewTicker(d.Config.PollInterval)
	defer poll.Stop()
	for {
		n, err := d.ProcessOnce(ctx)
		if err != nil && ctx.Err() == nil {
			d.Logger.Error("process queued events", slog.Any("error", err))
		}
		if ctx.Err() != nil {
			return
		}
		if n > 0 && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-d.wake:
		case <-poll.C:
		}
	}
}

// ProcessOnce claims and processes one batch of each kind, and returns how many events it
// claimed.
func (d *Digester) ProcessOnce(ctx context.Context) (int, error) {
	total := 0
	var errs []error
	for _, kind := range d.kinds {
		claimed, err := d.Store.ClaimEvents(ctx, kind, d.owner, d.Config.BatchSize, d.Config.Lease)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		total += len(claimed)
		if len(claimed) == 0 {
			continue
		}
		// Finish the batch even if shutdown begins: its rows are claimed, and stopping now
		// would leave them waiting until the lease ends.
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), d.Config.Lease)
		err = d.process(work, kind, claimed)
		cancel()
		if err != nil {
			errs = append(errs, err)
		}
	}
	return total, errors.Join(errs...)
}

func (d *Digester) process(ctx context.Context, kind string, claimed []store.ClaimedEvent) error {
	decode := d.Decoders[kind]
	var (
		batch  []store.NewEvent
		source = map[int64]store.ClaimedEvent{}
		errs   []error
	)
	for _, c := range claimed {
		e, err := d.prepare(decode, c)
		if err != nil {
			// The payload itself is bad, so trying again cannot help.
			d.Logger.Warn("event could not be read and was set aside",
				slog.Int64("project_id", c.ProjectID), slog.String("event_id", c.EventID), slog.Any("error", err))
			errs = append(errs, d.Store.FailEvent(ctx, c.ID, err.Error()))
			continue
		}
		batch = append(batch, e)
		source[c.ID] = c
	}
	if len(batch) == 0 {
		return errors.Join(errs...)
	}

	res, err := d.Store.SaveEvents(ctx, batch)
	if err == nil {
		d.logSaved(kind, res)
		return errors.Join(errs...)
	}
	if db.IsTransient(err) {
		return errors.Join(append(errs, d.postpone(ctx, batch, err))...)
	}
	if len(batch) == 1 {
		return errors.Join(append(errs, d.retryOrFail(ctx, source[batch[0].QueueID], err))...)
	}
	// Save the events one by one, so one that keeps failing does not hold back the others.
	d.Logger.Warn("saving a batch failed; saving its events one at a time", slog.Int("events", len(batch)), slog.Any("error", err))
	for _, e := range batch {
		res, err := d.Store.SaveEvents(ctx, []store.NewEvent{e})
		switch {
		case db.IsTransient(err):
			errs = append(errs, d.postpone(ctx, []store.NewEvent{e}, err))
			continue
		case err != nil:
			errs = append(errs, d.retryOrFail(ctx, source[e.QueueID], err))
			continue
		}
		d.logSaved(kind, res)
	}
	return errors.Join(errs...)
}

func (d *Digester) logSaved(kind string, res store.SaveResult) {
	if res.Alerts > 0 && d.AlertsQueued != nil {
		d.AlertsQueued()
	}
	d.Logger.Debug("events processed", slog.String("kind", kind), slog.Int("saved", res.Saved),
		slog.Int("duplicates", res.Duplicates), slog.Int("dropped", res.Dropped),
		slog.Int("new_issues", res.NewIssues), slog.Int("regressed", res.Regressed),
		slog.Int("woken", res.Woken), slog.Int("alerts", res.Alerts))
}

// postpone schedules events to be tried again after a database problem, without using up
// their attempts: an outage should delay events, not set them aside. If the database cannot
// even take that, the events stay claimed and are tried again once their lease ends.
func (d *Digester) postpone(ctx context.Context, events []store.NewEvent, cause error) error {
	d.Logger.Warn("saving events failed; trying again later", slog.Int("events", len(events)), slog.Any("error", cause))
	ids := make([]int64, 0, len(events))
	for _, e := range events {
		ids = append(ids, e.QueueID)
	}
	return d.Store.PostponeEvents(ctx, ids, d.now().Add(d.Config.RetryDelay), cause.Error())
}

// retryOrFail schedules another attempt with exponential backoff, or sets the event aside once
// it has used its attempts.
func (d *Digester) retryOrFail(ctx context.Context, c store.ClaimedEvent, cause error) error {
	if c.Attempts >= d.Config.MaxAttempts {
		d.Logger.Error("event failed too often and was set aside",
			slog.Int64("project_id", c.ProjectID), slog.String("event_id", c.EventID),
			slog.Int("attempts", c.Attempts), slog.Any("error", cause))
		return d.Store.FailEvent(ctx, c.ID, cause.Error())
	}
	delay := d.Config.RetryDelay << min(c.Attempts-1, 20)
	return d.Store.RetryEvent(ctx, c.ID, d.now().Add(delay), cause.Error())
}

// prepare decodes, groups and encodes one queued event.
func (d *Digester) prepare(decode Decoder, c store.ClaimedEvent) (store.NewEvent, error) {
	e, err := decode(c.Payload, c.ProjectID, c.ReceivedAt)
	if err != nil {
		return store.NewEvent{}, err
	}
	// A device with a wrong clock would misplace the event in time; one dated years back would
	// even be deleted by retention right after it is stored.
	if e.Timestamp.After(c.ReceivedAt.Add(d.Config.MaxClockSkew)) || e.Timestamp.Before(c.ReceivedAt.Add(-d.Config.MaxEventAge)) {
		e.Timestamp = c.ReceivedAt
	}
	// The queue's id is the one the SDK was given in its response.
	e.EventID = c.EventID
	g := grouping.Group(e)
	payload, err := event.Encode(e)
	if err != nil {
		return store.NewEvent{}, err
	}
	metadata, err := json.Marshal(g.Metadata)
	if err != nil {
		return store.NewEvent{}, err
	}
	return store.NewEvent{
		QueueID:         c.ID,
		ProjectID:       c.ProjectID,
		EventID:         c.EventID,
		Hash:            g.Hash,
		GroupingVersion: grouping.Version,
		Type:            string(g.Type),
		Title:           g.Title,
		Culprit:         g.Culprit,
		Metadata:        string(metadata),
		Level:           string(e.Level),
		Platform:        e.Platform,
		Timestamp:       e.Timestamp,
		ReceivedAt:      c.ReceivedAt,
		Release:         e.Release,
		Environment:     e.Environment,
		TraceID:         e.TraceID,
		UserKey:         e.User.Key(),
		Tags:            e.IndexedTags(),
		Payload:         payload,
	}, nil
}
