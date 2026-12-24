package lockers

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/lock"
	"github.com/cjdias/flam-in-go/pkg/flam/lock/lockers/memory"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// skewedClock is a fake clock whose Now runs ahead of its timers, and of
// its Until, by the skew, so that the store of a memory locker reads a
// time its locks have not reached yet.
type skewedClock struct {
	*testutil.Clock

	skew atomic.Int64
}

func (c *skewedClock) Now() time.Time {
	return c.Clock.Now().Add(time.Duration(c.skew.Load()))
}

// erroredContext is a context whose Err is the error while its Done
// never closes.
type erroredContext struct {
	context.Context

	err error
}

func (c erroredContext) Err() error {
	return c.err
}

func Test_Memory(t *testing.T) {
	t.Run("should declare the driver and fields", func(t *testing.T) {
		testutil.Equal(t, "Driver", memory.Driver, "flam.lock.lockers.driver.memory")
		testutil.Equal(t, "ErrorFieldField", memory.ErrorFieldField, "field")
		testutil.Equal(t, "ErrInvalidField", memory.ErrInvalidField.Error(), "invalid memory locker field")
		testutil.Equal(t, "ErrClock", memory.ErrClock.Error(), "unable to get memory locker clock")
	})

	t.Run("should create the locker of the defaults", func(t *testing.T) {
		clock := testutil.NewClock(now)
		l, err := newLocker(t, container.Bag{factory.ConfigFieldDriver: memory.Driver}, map[string]any{
			lock.DefaultRetryIntervalConfigPath: "2s",
			lock.DefaultRetryJitterConfigPath:   time.Duration(0),
			lock.DefaultAutoRefreshConfigPath:   false,
		}, clock, false)
		testutil.NoError(t, err)
		testutil.Equal(t, "Id()", l.Id(), "main")

		held := tryAcquire(t, l, "job")
		done := make(chan error, 1)
		go func() {
			_, err := l.Acquire(context.Background(), "job", ttl)
			done <- err
		}()
		waitTimers(t, clock, 2)
		testutil.NoError(t, held.Release(context.Background()))
		waitTimers(t, clock, 1)
		clock.Advance(time.Second) // short of the 2s interval
		select {
		case err := <-done:
			t.Fatalf("Acquire() = %v before the retry interval elapsed", err)
		default:
		}
		clock.Advance(time.Second)
		testutil.NoError(t, <-done)
	})

	t.Run("should fail with an invalid field", func(t *testing.T) {
		for _, c := range []struct {
			name  string
			field string
			value any
		}{
			{"zero retry interval", lock.ConfigFieldRetryInterval, "0s"},
			{"unparsable retry interval", lock.ConfigFieldRetryInterval, "x"},
			{"negative retry jitter", lock.ConfigFieldRetryJitter, "-1s"},
			{"non-boolean auto refresh", lock.ConfigFieldAutoRefresh, "yes"},
		} {
			t.Run(c.name, func(t *testing.T) {
				_, err := newLocker(t, container.Bag{factory.ConfigFieldDriver: memory.Driver, c.field: c.value}, nil, testutil.NewClock(now), false)
				testutil.Error(t, errors.Unwrap(err), memory.ErrInvalidField, "unable to create memory locker: invalid memory locker field",
					map[string]any{lock.ErrorFieldID: "main", memory.ErrorFieldField: c.field})
			})
		}
	})

	t.Run("should fail without a clock", func(t *testing.T) {
		_, err := newLocker(t, container.Bag{factory.ConfigFieldDriver: memory.Driver}, nil, nil, false)
		testutil.Error(t, errors.Unwrap(err), memory.ErrClock, "unable to create memory locker: unable to get memory locker clock",
			map[string]any{lock.ErrorFieldID: "main"})
	})

	t.Run("should fail with a done context", func(t *testing.T) {
		h := newHarness(t, memory.Driver, nil)
		held := tryAcquire(t, h.first, "job")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, ok, err := h.first.TryAcquire(ctx, "other", ttl)
		testutil.Error(t, err, lock.ErrStorage, "unable to try to acquire lock: lock storage failure: context canceled", keyErr("first", "other"))
		testutil.Equal(t, "ok", ok, false)
		// a context whose Done never closes, so that the refresh reaches
		// the store, which reads its Err, rather than ending on Done
		err = held.Refresh(erroredContext{Context: context.Background(), err: context.Canceled}, ttl)
		testutil.Error(t, err, lock.ErrStorage, "unable to refresh lock: lock storage failure: context canceled", keyErr("first", "job"))
		err = held.Release(ctx)
		testutil.Error(t, err, lock.ErrStorage, "unable to release lock: lock storage failure: context canceled", keyErr("first", "job"))
		if !isLost(held) {
			t.Fatal("a failed release did not end the lock")
		}
		notAcquired(t, h.first, "job")                          // the key is left to expire
		testutil.NoError(t, held.Release(context.Background())) // unless released again
		tryAcquire(t, h.first, "job")
	})

	t.Run("should end a lock whose release fails, its key expiring by its ttl", func(t *testing.T) {
		h := newHarness(t, memory.Driver, autoRefresh)
		held := tryAcquire(t, h.first, "job")
		waitTimers(t, h.clock, 1)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		err := held.Release(ctx)
		testutil.Error(t, err, lock.ErrStorage, "unable to release lock: lock storage failure: context canceled", keyErr("first", "job"))
		waitLost(t, held)
		waitTimers(t, h.clock, 0) // the automatic refreshes stopped
		notAcquired(t, h.first, "job")
		h.clock.Advance(ttl)
		testutil.Equal(t, "Fence()", tryAcquire(t, h.first, "job").Fence(), int64(2))
	})

	t.Run("should lose a lock its store finds expired when refreshed", func(t *testing.T) {
		clock := &skewedClock{Clock: testutil.NewClock(now)}
		l, err := newLocker(t, container.Bag{factory.ConfigFieldDriver: memory.Driver, lock.ConfigFieldAutoRefresh: false}, nil, clock, false)
		testutil.NoError(t, err)
		held := tryAcquire(t, l, "job")
		clock.skew.Store(int64(ttl))
		err = held.Refresh(context.Background(), ttl)
		testutil.Error(t, err, lock.ErrNotHeld, "unable to refresh lock: lock not held", keyErr("main", "job"))
		waitLost(t, held)
	})

	t.Run("should lose a lock its automatic refresh finds expired", func(t *testing.T) {
		h := newHarness(t, memory.Driver, autoRefresh)
		held := tryAcquire(t, h.first, "job")
		waitTimers(t, h.clock, 1)
		h.clock.Advance(10 * time.Second) // the refresh due at 1s reads 10s
		waitLost(t, held)
		testutil.Equal(t, "Fence()", tryAcquire(t, h.first, "job").Fence(), int64(2))
	})
}
