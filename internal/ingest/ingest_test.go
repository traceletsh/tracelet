package ingest

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/traceletsh/tracelet/internal/store"
)

type lookups struct {
	mu    sync.Mutex
	keys  map[string]store.IngestKey
	err   error
	calls int
	// during runs inside a lookup, to simulate a change racing with it.
	during func()
}

func (l *lookups) lookup(_ context.Context, pk string) (store.IngestKey, error) {
	l.mu.Lock()
	l.calls++
	k, ok := l.keys[pk]
	err, during := l.err, l.during
	l.mu.Unlock()
	if during != nil {
		during()
	}
	if err != nil {
		return store.IngestKey{}, err
	}
	if !ok {
		return store.IngestKey{}, store.ErrNotFound
	}
	return k, nil
}

func TestKeyCache(t *testing.T) {
	l := &lookups{keys: map[string]store.IngestKey{"abc": {ID: 1, ProjectID: 2, Active: true}}}
	c := NewKeyCache(l.lookup, time.Minute)
	now := time.Now()
	c.SetClock(func() time.Time { return now })
	ctx := t.Context()

	k, found, err := c.Get(ctx, "abc")
	if err != nil || !found || k.ID != 1 {
		t.Fatalf("Get = %+v, %v, %v", k, found, err)
	}
	if _, _, _ = c.Get(ctx, "abc"); l.calls != 1 {
		t.Errorf("cached key looked up %d times", l.calls)
	}

	if _, found, err := c.Get(ctx, "missing"); found || err != nil {
		t.Fatalf("missing key: found %v, err %v", found, err)
	}
	if _, _, _ = c.Get(ctx, "missing"); l.calls != 2 {
		t.Errorf("unknown keys are not cached: %d lookups", l.calls)
	}

	l.keys["abc"] = store.IngestKey{ID: 1, ProjectID: 2, Active: false}
	now = now.Add(time.Minute)
	if k, _, _ := c.Get(ctx, "abc"); k.Active || l.calls != 3 {
		t.Errorf("after the TTL: key %+v, %d lookups", k, l.calls)
	}

	l.keys["abc"] = store.IngestKey{ID: 1, ProjectID: 2, Active: true}
	c.Invalidate()
	if k, _, _ := c.Get(ctx, "abc"); !k.Active || l.calls != 4 {
		t.Errorf("after Invalidate: key %+v, %d lookups", k, l.calls)
	}
}

func TestKeyCacheErrorsAreNotCached(t *testing.T) {
	l := &lookups{err: errors.New("database is down")}
	c := NewKeyCache(l.lookup, time.Minute)
	if _, _, err := c.Get(t.Context(), "abc"); err == nil {
		t.Fatal("expected the lookup error")
	}
	l.err = nil
	l.keys = map[string]store.IngestKey{"abc": {ID: 1}}
	if _, found, err := c.Get(t.Context(), "abc"); !found || err != nil {
		t.Fatalf("after recovery: found %v, err %v", found, err)
	}
}

// A lookup that read the old row while the key changed must not cache that row.
func TestKeyCacheInvalidateDuringLookup(t *testing.T) {
	l := &lookups{keys: map[string]store.IngestKey{"abc": {ID: 1, Active: true}}}
	c := NewKeyCache(l.lookup, time.Minute)
	l.during = func() {
		l.during = nil
		l.keys["abc"] = store.IngestKey{ID: 1, Active: false}
		c.Invalidate()
	}
	if k, _, _ := c.Get(t.Context(), "abc"); !k.Active {
		t.Fatal("the racing lookup should still answer with what it read")
	}
	if k, _, _ := c.Get(t.Context(), "abc"); k.Active {
		t.Error("stale key was cached across Invalidate")
	}
}

func TestKeyCacheIsBounded(t *testing.T) {
	l := &lookups{}
	c := NewKeyCache(l.lookup, time.Hour)
	for i := range maxCachedKeys + 10 {
		_, _, _ = c.Get(t.Context(), strconv.Itoa(i))
	}
	if n := len(c.entries); n > maxCachedKeys {
		t.Errorf("cache holds %d entries", n)
	}
}

func TestRateLimiter(t *testing.T) {
	r := NewRateLimiter()
	now := time.Date(2026, 12, 17, 10, 0, 50, 0, time.UTC)
	r.SetClock(func() time.Time { return now })
	perMinute := &store.RateLimit{Count: 3, Window: time.Minute}

	if ok, _ := r.Allow(1, CategoryErrors, nil, 1000); !ok {
		t.Fatal("no limit must allow everything")
	}
	if ok, _ := r.Allow(1, CategoryErrors, perMinute, 2); !ok {
		t.Fatal("2 of 3")
	}
	if ok, wait := r.Allow(1, CategoryErrors, perMinute, 2); ok || wait != 10*time.Second {
		t.Fatalf("2 more = %v, %v; want rejected until the minute ends", ok, wait)
	}
	if ok, _ := r.Allow(1, CategoryErrors, perMinute, 1); !ok {
		t.Fatal("a rejected batch must not use up the limit")
	}
	if ok, _ := r.Allow(1, CategoryErrors, perMinute, 1); ok {
		t.Fatal("4th event allowed")
	}
	if ok, _ := r.Allow(2, CategoryErrors, perMinute, 3); !ok {
		t.Fatal("keys must be counted separately")
	}
	if ok, _ := r.Allow(1, CategorySpans, perMinute, 3); !ok {
		t.Fatal("spans must be counted apart from errors")
	}
	if ok, _ := r.Allow(1, CategoryErrors, perMinute, 0); !ok {
		t.Fatal("nothing to count must always be allowed")
	}

	now = now.Add(10 * time.Second)
	if ok, _ := r.Allow(1, CategoryErrors, perMinute, 3); !ok {
		t.Fatal("new window")
	}

	// Changing the limit starts counting again under the new one.
	if ok, _ := r.Allow(1, CategoryErrors, &store.RateLimit{Count: 5, Window: time.Minute}, 5); !ok {
		t.Fatal("raised limit")
	}
}

func TestRateLimiterConcurrent(t *testing.T) {
	r := NewRateLimiter()
	limit := &store.RateLimit{Count: 100, Window: time.Hour}
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		allowed int
	)
	for range 20 {
		wg.Go(func() {
			for range 20 {
				if ok, _ := r.Allow(1, CategoryErrors, limit, 1); ok {
					mu.Lock()
					allowed++
					mu.Unlock()
				}
			}
		})
	}
	wg.Wait()
	// Could straddle an hour boundary, which allows up to twice the limit.
	if allowed != 100 && allowed > 200 {
		t.Errorf("allowed %d of 400 with a limit of 100", allowed)
	}
}
