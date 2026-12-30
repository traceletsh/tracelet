package ingest

import (
	"sync"
	"time"

	"github.com/traceletsh/tracelet/internal/store"
)

// RateLimiter enforces client key rate limits in fixed windows aligned to the clock (a limit
// per hour resets on the hour). Counts live in memory, so each server counts on its own.
type RateLimiter struct {
	now func() time.Time

	mu      sync.Mutex
	windows map[counter]*window
}

// Category is a kind of data a key's limits count apart.
type Category int

const (
	CategoryErrors Category = iota
	CategorySpans
	CategoryLogs
)

type counter struct {
	keyID    int64
	category Category
}

type window struct {
	limit store.RateLimit
	start time.Time
	count int
}

func NewRateLimiter() *RateLimiter {
	return &RateLimiter{now: time.Now, windows: map[counter]*window{}}
}

// SetClock replaces the limiter's clock; for tests.
func (r *RateLimiter) SetClock(now func() time.Time) { r.now = now }

// Allow counts n items of a category against the key's limit for it. If they don't all fit,
// none are counted and retryAfter says when the window resets.
func (r *RateLimiter) Allow(keyID int64, c Category, limit *store.RateLimit, n int) (ok bool, retryAfter time.Duration) {
	if limit == nil || n == 0 {
		return true, 0
	}
	now := r.now()
	start := now.Truncate(limit.Window)

	r.mu.Lock()
	defer r.mu.Unlock()
	k := counter{keyID, c}
	w := r.windows[k]
	if w == nil || w.limit != *limit || !w.start.Equal(start) {
		w = &window{limit: *limit, start: start}
		r.windows[k] = w
	}
	if w.count+n > limit.Count {
		return false, start.Add(limit.Window).Sub(now)
	}
	w.count += n
	return true, 0
}
