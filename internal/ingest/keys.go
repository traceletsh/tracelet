// Package ingest holds what every intake protocol shares: client key lookup and rate limits.
package ingest

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/tracelet-sh/tracelet/internal/store"
)

// maxCachedKeys bounds memory when clients send many unknown keys; the cache starts over once full.
const maxCachedKeys = 10000

// KeyCache remembers client key lookups, including keys that do not exist, for a short time so
// that every event does not cost a database read. Invalidate drops everything after a key or
// project changes, so disabling a key takes effect at once on this server.
type KeyCache struct {
	lookup func(ctx context.Context, publicKey string) (store.IngestKey, error)
	ttl    time.Duration
	now    func() time.Time

	mu         sync.Mutex
	entries    map[string]cachedKey
	generation uint64
}

type cachedKey struct {
	key     store.IngestKey
	found   bool
	expires time.Time
}

func NewKeyCache(lookup func(ctx context.Context, publicKey string) (store.IngestKey, error), ttl time.Duration) *KeyCache {
	return &KeyCache{lookup: lookup, ttl: ttl, now: time.Now, entries: map[string]cachedKey{}}
}

// SetClock replaces the cache's clock; for tests.
func (c *KeyCache) SetClock(now func() time.Time) { c.now = now }

// Get returns the key and whether it exists.
func (c *KeyCache) Get(ctx context.Context, publicKey string) (store.IngestKey, bool, error) {
	c.mu.Lock()
	e, ok := c.entries[publicKey]
	generation := c.generation
	c.mu.Unlock()
	if ok && c.now().Before(e.expires) {
		return e.key, e.found, nil
	}

	k, err := c.lookup(ctx, publicKey)
	found := err == nil
	if errors.Is(err, store.ErrNotFound) {
		err = nil
	}
	if err != nil {
		return store.IngestKey{}, false, err
	}

	c.mu.Lock()
	// A lookup that raced with Invalidate may have read the old row; don't keep it.
	if c.generation == generation {
		if len(c.entries) >= maxCachedKeys {
			clear(c.entries)
		}
		c.entries[publicKey] = cachedKey{key: k, found: found, expires: c.now().Add(c.ttl)}
	}
	c.mu.Unlock()
	return k, found, nil
}

func (c *KeyCache) Invalidate() {
	c.mu.Lock()
	clear(c.entries)
	c.generation++
	c.mu.Unlock()
}
