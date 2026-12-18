package ingest

import (
	"sync"
	"time"

	"github.com/tracelet-sh/tracelet/internal/store"
)

// RateLimiter enforces client key rate limits in fixed windows aligned to the clock (a limit
// per hour resets on the hour). Counts live in memory, so each server counts on its own.
type RateLimiter struct {
	now func() time.Time

	mu      sync.Mutex
	windows map[int64]*window
}

type window struct {
	limit store.RateLimit
	start time.Time
	count int
}

func NewRateLimiter() *RateLimiter {
	return &RateLimiter{now: time.Now, windows: map[int64]*window{}}
}

// SetClock replaces the limiter's clock; for tests.
func (r *RateLimiter) SetClock(now func() time.Time) { r.now = now }

// Allow counts n events against the key's limit. If they don't all fit, none are counted and
// retryAfter says when the window resets.
func (r *RateLimiter) Allow(keyID int64, limit *store.RateLimit, n int) (ok bool, retryAfter time.Duration) {
	if limit == nil || n == 0 {
		return true, 0
	}
	now := r.now()
	start := now.Truncate(limit.Window)

	r.mu.Lock()
	defer r.mu.Unlock()
	w := r.windows[keyID]
	if w == nil || w.limit != *limit || !w.start.Equal(start) {
		w = &window{limit: *limit, start: start}
		r.windows[keyID] = w
	}
	if w.count+n > limit.Count {
		return false, start.Add(limit.Window).Sub(now)
	}
	w.count += n
	return true, 0
}
