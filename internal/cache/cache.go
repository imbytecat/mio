// Package cache keeps what takes long to make, such as lists that were read
// and files that were written, for as long as there is room.
package cache

import (
	"container/list"
	"sync"

	"golang.org/x/sync/singleflight"

	"github.com/imbytecat/mio/internal/logs"
)

// Cache has one version of everything in it. It drops what was not used for
// longest when all of it together gets too large.
type Cache struct {
	flights singleflight.Group

	mu    sync.Mutex
	max   int
	size  int
	items map[string]*list.Element
	// order has every *item, the last used first.
	order list.List
}

type item struct {
	key, version string
	value        any
	size         int
}

// overhead is about what an item takes besides its content.
const overhead = 4 << 10

// New returns a cache for content of max bytes in all.
func New(max int) *Cache {
	return &Cache{max: max, items: map[string]*list.Element{}}
}

// Fixed is the version of what never changes under its key.
func Fixed() string { return "" }

// Get returns the value of key in its current version: the one there is, or
// the one load makes, which says how many bytes it takes. Whoever asks for the
// same meanwhile waits for it. It is made again the next time when load failed
// or crashed, or when the version changed on the way, as it may be of either
// then.
func Get[T any](c *Cache, key string, version func() string, load func() (T, int, error)) (T, error) {
	now := version()
	if v, ok := c.find(key, now); ok {
		return v.(T), nil
	}
	v, err, _ := c.flights.Do(key+"\n"+now, func() (_ any, err error) {
		defer logs.Caught(&err)
		v, size, err := load()
		if err == nil && version() == now {
			c.put(&item{key, now, v, size + len(key) + len(now) + overhead})
		}
		return v, err
	})
	out, _ := v.(T)
	return out, err
}

func (c *Cache) find(key, version string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[key]
	if !ok || e.Value.(*item).version != version {
		return nil, false
	}
	c.order.MoveToFront(e)
	return e.Value.(*item).value, true
}

func (c *Cache) put(it *item) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.items[it.key]; ok {
		c.drop(e)
	}
	c.items[it.key] = c.order.PushFront(it)
	c.size += it.size
	// The new one stays however large it is, as it is in use.
	for c.size > c.max && c.order.Len() > 1 {
		c.drop(c.order.Back())
	}
}

func (c *Cache) drop(e *list.Element) {
	it := c.order.Remove(e).(*item)
	delete(c.items, it.key)
	c.size -= it.size
}
