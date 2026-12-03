package ttlcache

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// The test lives next to the package, unlike the other tests of flam,
// since an internal package cannot be imported from the tests directory.

var errBoom = errors.New("boom")

// clock is a flam.IClock whose time only changes when advanced; its other
// methods are not implemented.
type clock struct {
	flam.IClock

	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// advance moves the time of the clock forward by d.
func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// loader is a load counting its calls, returning the value of its call
// number, or err, after waiting for gate when not nil.
type loader struct {
	calls atomic.Int32
	err   error
	gate  chan struct{}
}

func (l *loader) load(ctx context.Context) (int, error) {
	n := int(l.calls.Add(1))
	if l.gate != nil {
		select {
		case <-l.gate:
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	return n, l.err
}

// equal fails the test when got is not want.
func equal[T comparable](t *testing.T, name string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

// get returns the value of the key, failing the test on an error.
func get(t *testing.T, c *Cache[int], l *loader) int {
	t.Helper()
	value, err := c.Get(context.Background(), "k", l.load)
	if err != nil {
		t.Fatalf("Get() = %v", err)
	}
	return value
}

func Test_Cache_Get(t *testing.T) {
	t.Run("should keep the value for the ttl", func(t *testing.T) {
		clk := &clock{now: time.Unix(0, 0)}
		c, l := New[int](clk, time.Minute), &loader{}
		equal(t, "first", get(t, c, l), 1)
		clk.advance(time.Minute - time.Nanosecond)
		equal(t, "kept", get(t, c, l), 1)
		clk.advance(time.Nanosecond)
		equal(t, "expired", get(t, c, l), 2)
	})

	t.Run("should keep nothing with a zero ttl", func(t *testing.T) {
		c, l := New[int](&clock{}, 0), &loader{}
		equal(t, "first", get(t, c, l), 1)
		equal(t, "second", get(t, c, l), 2)
	})

	t.Run("should not keep a failed load", func(t *testing.T) {
		c, l := New[int](&clock{}, time.Minute), &loader{err: errBoom}
		_, err := c.Get(context.Background(), "k", l.load)
		equal(t, "error", err, errBoom)
		l.err = nil
		equal(t, "loaded again", get(t, c, l), 2)
	})

	t.Run("should share the load of the callers missing the key together", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			err  error
		}{
			{"value", nil},
			{"error", errBoom},
		} {
			t.Run(tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					c, l := New[int](&clock{}, 0), &loader{err: tc.err, gate: make(chan struct{})}
					type result struct {
						value int
						err   error
					}
					results := make(chan result, 3)
					for range 3 {
						go func() {
							value, err := c.Get(context.Background(), "k", l.load)
							results <- result{value, err}
						}()
					}
					synctest.Wait()
					equal(t, "loads", l.calls.Load(), int32(1))
					close(l.gate)
					for range 3 {
						r := <-results
						equal(t, "value", r.value, 1)
						equal(t, "error", r.err, tc.err)
					}
				})
			})
		}
	})

	t.Run("should stop waiting when the context of the caller is done", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c, l := New[int](&clock{}, 0), &loader{gate: make(chan struct{})}
			go func() { _, _ = c.Get(context.Background(), "k", l.load) }()
			synctest.Wait()
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			_, err := c.Get(ctx, "k", l.load)
			equal(t, "error", err, context.Canceled)
			close(l.gate)
		})
	})

	t.Run("should load again when the load failed with its context done", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c, l := New[int](&clock{}, 0), &loader{gate: make(chan struct{})}
			ctx, cancel := context.WithCancel(context.Background())
			first := make(chan error, 1)
			go func() {
				_, err := c.Get(ctx, "k", l.load)
				first <- err
			}()
			synctest.Wait()
			second := make(chan int, 1)
			go func() {
				value, _ := c.Get(context.Background(), "k", l.load)
				second <- value
			}()
			synctest.Wait()
			cancel()
			equal(t, "first error", <-first, context.Canceled)
			synctest.Wait()
			close(l.gate)
			equal(t, "second value", <-second, 2)
		})
	})

	t.Run("should release the waiting callers when the load panics", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := New[int](&clock{}, time.Minute)
			gate := make(chan struct{})
			panicked := make(chan any, 1)
			go func() {
				defer func() { panicked <- recover() }()
				_, _ = c.Get(context.Background(), "k", func(context.Context) (int, error) {
					<-gate
					panic(errBoom)
				})
			}()
			synctest.Wait()
			waiter := make(chan error, 1)
			go func() {
				_, err := c.Get(context.Background(), "k", (&loader{}).load)
				waiter <- err
			}()
			synctest.Wait()
			close(gate)
			equal(t, "panic", <-panicked, any(errBoom))
			equal(t, "waiter error", <-waiter, errPanic)
			equal(t, "not kept", get(t, c, &loader{}), 1)
		})
	})
}

func Test_Cache_Clear(t *testing.T) {
	t.Run("should drop the values kept", func(t *testing.T) {
		c, l := New[int](&clock{}, time.Minute), &loader{}
		equal(t, "first", get(t, c, l), 1)
		c.Clear()
		equal(t, "after clear", get(t, c, l), 2)
	})

	t.Run("should not keep the value of a load under way", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c, l := New[int](&clock{}, time.Minute), &loader{gate: make(chan struct{})}
			done := make(chan int, 1)
			go func() {
				value, _ := c.Get(context.Background(), "k", l.load)
				done <- value
			}()
			synctest.Wait()
			c.Clear()
			close(l.gate)
			equal(t, "loaded", <-done, 1)
			l.gate = nil
			equal(t, "loaded again", get(t, c, l), 2)
		})
	})
}
