package auth

import (
	"sync"
	"time"
)

// Limiter is an in-memory token bucket per key: each key may make Burst attempts, refilled
// evenly over Window. Limits are per process, which is enough to slow down password guessing.
type Limiter struct {
	burst  float64
	window time.Duration
	now    func() time.Time

	maxKeys int

	mu        sync.Mutex
	buckets   map[string]*bucket
	lastSweep time.Time
}

// defaultMaxKeys bounds the keys held, so attempts under ever new keys cannot grow the map
// without end.
const defaultMaxKeys = 100_000

type bucket struct {
	tokens float64
	last   time.Time
}

func NewLimiter(burst int, window time.Duration) *Limiter {
	return &Limiter{burst: float64(burst), window: window, now: time.Now, buckets: map[string]*bucket{}, maxKeys: defaultMaxKeys}
}

// Allow takes one attempt for key. When it refuses, it also says how long until the next one.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.sweep(now)
	b, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) >= l.maxKeys {
			for k := range l.buckets {
				delete(l.buckets, k)
				break
			}
		}
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}
	b.tokens = min(l.burst, b.tokens+l.refill(now.Sub(b.last)))
	b.last = now
	if b.tokens < 1 {
		perToken := time.Duration(float64(l.window) / l.burst)
		return false, time.Duration((1 - b.tokens) * float64(perToken))
	}
	b.tokens--
	return true, 0
}

func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.buckets, key)
}

func (l *Limiter) refill(elapsed time.Duration) float64 {
	return l.burst * float64(elapsed) / float64(l.window)
}

// sweep drops buckets that have refilled completely, so the map only holds recent offenders.
func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.lastSweep) < l.window {
		return
	}
	l.lastSweep = now
	for k, b := range l.buckets {
		if now.Sub(b.last) >= l.window {
			delete(l.buckets, k)
		}
	}
}
