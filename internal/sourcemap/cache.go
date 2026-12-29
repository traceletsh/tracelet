package sourcemap

import (
	"container/list"
	"sync"
	"time"
)

// cache keeps the most recently used values up to a total weight, each for at most ttl when
// ttl is set.
type cache[K comparable, V any] struct {
	mu     sync.Mutex
	max    int64
	weight int64
	ttl    time.Duration
	now    func() time.Time
	order  *list.List
	items  map[K]*list.Element
}

type cacheEntry[K comparable, V any] struct {
	key     K
	value   V
	weight  int64
	expires time.Time
}

func newCache[K comparable, V any](max int64, ttl time.Duration, now func() time.Time) *cache[K, V] {
	return &cache[K, V]{max: max, ttl: ttl, now: now, order: list.New(), items: map[K]*list.Element{}}
}

func (c *cache[K, V]) get(k K) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[k]
	if !ok {
		var zero V
		return zero, false
	}
	e := el.Value.(*cacheEntry[K, V])
	if c.ttl > 0 && !c.now().Before(e.expires) {
		c.remove(el)
		var zero V
		return zero, false
	}
	c.order.MoveToFront(el)
	return e.value, true
}

// put skips values heavier than the whole cache.
func (c *cache[K, V]) put(k K, v V, weight int64) {
	if weight > c.max {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[k]; ok {
		c.remove(el)
	}
	e := &cacheEntry[K, V]{key: k, value: v, weight: weight}
	if c.ttl > 0 {
		e.expires = c.now().Add(c.ttl)
	}
	c.items[k] = c.order.PushFront(e)
	c.weight += weight
	for c.weight > c.max {
		c.remove(c.order.Back())
	}
}

func (c *cache[K, V]) remove(el *list.Element) {
	e := c.order.Remove(el).(*cacheEntry[K, V])
	delete(c.items, e.key)
	c.weight -= e.weight
}
