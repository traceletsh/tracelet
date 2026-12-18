// Package queue batches writes of accepted events so that many requests share one commit.
package queue

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

var (
	// ErrFull means more requests are waiting than the buffer holds; callers should ask the
	// client to retry later.
	ErrFull   = errors.New("queue is full")
	ErrClosed = errors.New("queue is closed")
)

type Options struct {
	// Window is how long the first request of a batch waits for others to join it.
	Window time.Duration
	// BatchSize ends a batch early once this many items are waiting.
	BatchSize int
	// Buffer is how many requests may wait for the writer.
	Buffer        int
	CommitTimeout time.Duration
	Logger        *slog.Logger
}

// Writer is a group commit: Write hands items to a single goroutine that commits the items of
// all requests arriving within Window in one call, then returns each request the outcome.
// A Write that returns nil has been committed.
type Writer[T any] struct {
	commit   func(context.Context, []T) error
	opts     Options
	requests chan *request[T]
	done     chan struct{}

	mu     sync.RWMutex
	closed bool
}

type request[T any] struct {
	items  []T
	result chan error
}

func NewWriter[T any](commit func(context.Context, []T) error, opts Options) *Writer[T] {
	w := &Writer[T]{
		commit:   commit,
		opts:     opts,
		requests: make(chan *request[T], opts.Buffer),
		done:     make(chan struct{}),
	}
	go w.run()
	return w
}

// Write blocks until items are committed, the commit fails, or ctx ends. If ctx ends first the
// items may still be committed.
func (w *Writer[T]) Write(ctx context.Context, items []T) error {
	if len(items) == 0 {
		return nil
	}
	req := &request[T]{items: items, result: make(chan error, 1)}

	w.mu.RLock()
	if w.closed {
		w.mu.RUnlock()
		return ErrClosed
	}
	select {
	case w.requests <- req:
		w.mu.RUnlock()
	default:
		w.mu.RUnlock()
		return ErrFull
	}

	select {
	case err := <-req.result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close stops accepting writes, commits everything already accepted and waits for it.
func (w *Writer[T]) Close() {
	w.mu.Lock()
	if !w.closed {
		w.closed = true
		close(w.requests)
	}
	w.mu.Unlock()
	<-w.done
}

func (w *Writer[T]) run() {
	defer close(w.done)
	timer := time.NewTimer(w.opts.Window)
	timer.Stop()
	for {
		first, ok := <-w.requests
		if !ok {
			return
		}
		batch, n := []*request[T]{first}, len(first.items)
		timer.Reset(w.opts.Window)
	collect:
		for n < w.opts.BatchSize {
			select {
			case req, ok := <-w.requests:
				if !ok {
					break collect
				}
				batch, n = append(batch, req), n+len(req.items)
			case <-timer.C:
				break collect
			}
		}
		timer.Stop()
		w.flush(batch, n)
	}
}

func (w *Writer[T]) flush(batch []*request[T], n int) {
	items := make([]T, 0, n)
	for _, req := range batch {
		items = append(items, req.items...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), w.opts.CommitTimeout)
	err := w.commit(ctx, items)
	cancel()
	if err != nil {
		w.opts.Logger.Error("commit queued events", slog.Int("events", n), slog.Any("error", err))
	}
	for _, req := range batch {
		req.result <- err
	}
}
