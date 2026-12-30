package queue

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type sink struct {
	mu      sync.Mutex
	batches [][]int
	err     error
	// block, if set, holds commits until it is closed; entered gets a value as each one starts.
	block   chan struct{}
	entered chan struct{}
	ctxs    []context.Context
}

func (s *sink) commit(ctx context.Context, items []int) error {
	if s.entered != nil {
		s.entered <- struct{}{}
	}
	if s.block != nil {
		<-s.block
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.batches = append(s.batches, slices.Clone(items))
	s.ctxs = append(s.ctxs, ctx)
	return s.err
}

func (s *sink) snapshot() [][]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.batches)
}

func options() Options {
	return Options{
		Window:        20 * time.Millisecond,
		BatchSize:     100,
		Buffer:        100,
		CommitTimeout: time.Second,
		Logger:        slog.New(slog.DiscardHandler),
	}
}

func TestWriteCommitsBeforeReturning(t *testing.T) {
	s := &sink{}
	w := NewWriter(s.commit, options())
	defer w.Close()
	if err := w.Write(t.Context(), []int{1, 2}); err != nil {
		t.Fatal(err)
	}
	if got := s.snapshot(); len(got) != 1 || !slices.Equal(got[0], []int{1, 2}) {
		t.Fatalf("batches = %v", got)
	}
	if err := w.Write(t.Context(), nil); err != nil {
		t.Fatalf("empty write: %v", err)
	}
	if got := s.snapshot(); len(got) != 1 {
		t.Errorf("an empty write committed: %v", got)
	}
}

func TestConcurrentWritesShareACommit(t *testing.T) {
	s := &sink{}
	opts := options()
	opts.Window = 200 * time.Millisecond
	w := NewWriter(s.commit, opts)
	defer w.Close()

	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			if err := w.Write(t.Context(), []int{i}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got := s.snapshot()
	if len(got) != 1 || len(got[0]) != 10 {
		t.Fatalf("batches = %v, want one batch of 10", got)
	}
}

func TestBatchSizeEndsTheWindowEarly(t *testing.T) {
	s := &sink{}
	opts := options()
	opts.Window = time.Hour
	opts.BatchSize = 3
	w := NewWriter(s.commit, opts)
	defer w.Close()

	done := make(chan error, 1)
	go func() { done <- w.Write(t.Context(), []int{1, 2}) }()
	select {
	case err := <-done:
		t.Fatalf("a batch below the size was committed before the window ended (err %v)", err)
	case <-time.After(50 * time.Millisecond):
	}
	if err := w.Write(t.Context(), []int{3}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := s.snapshot(); len(got) != 1 || len(got[0]) != 3 {
		t.Fatalf("batches = %v", got)
	}
}

func TestCommitErrorReachesEveryWriter(t *testing.T) {
	boom := errors.New("disk full")
	s := &sink{err: boom}
	w := NewWriter(s.commit, options())
	defer w.Close()

	var wg sync.WaitGroup
	for i := range 3 {
		wg.Go(func() {
			if err := w.Write(t.Context(), []int{i}); !errors.Is(err, boom) {
				t.Errorf("err = %v", err)
			}
		})
	}
	wg.Wait()
}

func TestFullBuffer(t *testing.T) {
	s := &sink{block: make(chan struct{}), entered: make(chan struct{}, 10)}
	opts := options()
	opts.Window = time.Millisecond
	opts.Buffer = 2
	w := NewWriter(s.commit, opts)

	// The first write blocks the writer in commit; two more fill the buffer.
	results := make(chan error, 3)
	go func() { results <- w.Write(context.Background(), []int{1}) }()
	<-s.entered
	for i := range 2 {
		go func() { results <- w.Write(context.Background(), []int{i + 2}) }()
	}
	waitFor(t, func() bool { return len(w.requests) == 2 })

	if err := w.Write(t.Context(), []int{9}); !errors.Is(err, ErrFull) {
		t.Fatalf("err = %v, want ErrFull", err)
	}
	close(s.block)
	for range 3 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	w.Close()
	total := 0
	for _, b := range s.snapshot() {
		total += len(b)
	}
	if total != 3 {
		t.Errorf("committed %d items, want 3", total)
	}
}

func TestCloseCommitsPendingWrites(t *testing.T) {
	synctest.Test(t, testCloseCommitsPendingWrites)
}

func testCloseCommitsPendingWrites(t *testing.T) {
	s := &sink{}
	opts := options()
	opts.Window = time.Hour
	w := NewWriter(s.commit, opts)

	results := make(chan error, 5)
	for i := range 5 {
		go func() { results <- w.Write(context.Background(), []int{i}) }()
	}
	// All five are waiting in the hour-long window.
	synctest.Wait()
	w.Close()
	for range 5 {
		if err := <-results; err != nil {
			t.Fatalf("pending write failed on Close: %v", err)
		}
	}
	total := 0
	for _, b := range s.snapshot() {
		total += len(b)
	}
	if total != 5 {
		t.Errorf("committed %d items, want 5", total)
	}

	if err := w.Write(t.Context(), []int{1}); !errors.Is(err, ErrClosed) {
		t.Errorf("write after Close: %v", err)
	}
	w.Close()
}

func TestWriteReturnsWhenCallerGivesUp(t *testing.T) {
	s := &sink{block: make(chan struct{})}
	w := NewWriter(s.commit, options())
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if err := w.Write(ctx, []int{1}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	close(s.block)
	w.Close()
	if got := s.snapshot(); len(got) != 1 {
		t.Errorf("accepted items must still be committed: %v", got)
	}
}

func TestCommitTimeout(t *testing.T) {
	s := &sink{}
	opts := options()
	opts.CommitTimeout = 5 * time.Second
	w := NewWriter(s.commit, opts)
	defer w.Close()
	if err := w.Write(t.Context(), []int{1}); err != nil {
		t.Fatal(err)
	}
	deadline, ok := s.ctxs[0].Deadline()
	if !ok || time.Until(deadline) > 5*time.Second {
		t.Errorf("commit context deadline = %v, %v", deadline, ok)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(time.Millisecond)
	}
}
