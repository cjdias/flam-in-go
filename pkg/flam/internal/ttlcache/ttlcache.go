// Package ttlcache holds the cache of the values read from a remote
// service, kept for a time to live, shared by the flam secret stores, and
// reading the value of a key once for the callers missing it together.
package ttlcache

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// Cache keeps the values of the keys loaded for its ttl, measured with its
// clock, keeping none for a zero ttl. The callers missing the value of a
// key together share a single load of it.
type Cache[V any] struct {
	ttl   time.Duration
	clock flam.IClock

	mu         sync.Mutex
	entries    map[string]entry[V]
	calls      map[string]*call[V]
	generation uint64 // incremented by Clear, so that no load before it is kept
}

// New returns an empty cache keeping the values for the ttl, measured with
// the clock, zero keeping none.
func New[V any](
	clock flam.IClock,
	ttl time.Duration,
) *Cache[V] {
	return &Cache[V]{
		ttl:     ttl,
		clock:   clock,
		entries: map[string]entry[V]{},
		calls:   map[string]*call[V]{},
	}
}

// Get returns the value of the key kept and not expired, or else loads it
// with load, under the context, keeping it when loaded without error. The
// callers missing the key while it is loaded wait for the load and share
// its value or error, unless their context is done first, failing then
// with its error, or the context of the load is done while it fails, the
// load being then done again under theirs.
func (c *Cache[V]) Get(
	ctx context.Context,
	key string,
	load func(ctx context.Context) (V, error),
) (V, error) {
	for {
		c.mu.Lock()
		if e, ok := c.entries[key]; ok && c.clock.Now().Before(e.expires) {
			c.mu.Unlock()
			return e.value, nil
		}
		if cl, ok := c.calls[key]; ok {
			c.mu.Unlock()
			select {
			case <-cl.done:
			case <-ctx.Done():
				var zero V
				return zero, ctx.Err()
			}
			if cl.err != nil && cl.canceled {
				continue
			}
			return cl.value, cl.err
		}
		cl := &call[V]{done: make(chan struct{})}
		c.calls[key] = cl
		generation := c.generation
		c.mu.Unlock()

		return c.run(ctx, key, cl, generation, load)
	}
}

// Clear drops the values kept, and those of the loads under way.
func (c *Cache[V]) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()

	clear(c.entries)
	c.generation++
}

// entry is a value kept until expires.
type entry[V any] struct {
	value   V
	expires time.Time
}

// call is a load under way, its value and error set once done is closed,
// along with whether its context was done when it failed.
type call[V any] struct {
	done     chan struct{}
	value    V
	err      error
	canceled bool
}

// run loads the value of the key, as the call, keeping it unless it failed,
// the ttl is zero or the cache was cleared since the generation, then
// releases the callers waiting for the call, even when the load panics,
// the call then failing with errPanic while the panic goes on.
func (c *Cache[V]) run(
	ctx context.Context,
	key string,
	cl *call[V],
	generation uint64,
	load func(ctx context.Context) (V, error),
) (V, error) {
	cl.err = errPanic
	defer func() {
		c.mu.Lock()
		delete(c.calls, key)
		if cl.err == nil && c.ttl > 0 && generation == c.generation {
			c.entries[key] = entry[V]{value: cl.value, expires: c.clock.Now().Add(c.ttl)}
		}
		c.mu.Unlock()
		close(cl.done)
	}()

	value, err := load(ctx)
	cl.value, cl.err, cl.canceled = value, err, ctx.Err() != nil
	return value, err
}

// errPanic is the error of the callers waiting for a load that panicked.
var errPanic = errors.New("ttlcache: load panicked")
