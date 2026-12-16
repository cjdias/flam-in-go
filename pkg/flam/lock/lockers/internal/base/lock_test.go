package base

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam/lock"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// The test lives next to the package, unlike the other tests of flam,
// since an internal package cannot be imported from the tests directory.

// refreshCall is a refresh received by a gatedBackend, answered by the
// test through its reply channel.
type refreshCall struct {
	ttl   time.Duration
	reply chan bool
}

// gatedBackend is a Backend acquiring every key, whose refreshes wait for
// the test to answer them, counting the refreshes it received.
type gatedBackend struct {
	calls    chan refreshCall
	received atomic.Int32
}

func (b *gatedBackend) Acquire(context.Context, string, string, time.Duration) (int64, bool, error) {
	return 1, true, nil
}

func (b *gatedBackend) Refresh(ctx context.Context, _, _ string, ttl time.Duration) (bool, error) {
	b.received.Add(1)
	c := refreshCall{ttl: ttl, reply: make(chan bool, 1)}
	select {
	case b.calls <- c:
	case <-ctx.Done():
		return false, ctx.Err()
	}
	return <-c.reply, nil
}

func (b *gatedBackend) Release(context.Context, string, string) (bool, error) {
	return true, nil
}

// next returns the next refresh received by the backend, failing the
// test after 5s.
func (b *gatedBackend) next(t *testing.T) refreshCall {
	t.Helper()
	select {
	case c := <-b.calls:
		return c
	case <-time.After(5 * time.Second):
		t.Fatal("the backend received no refresh")
		return refreshCall{}
	}
}

// newGatedLock returns a lock of the key "job" for 3s, not refreshed on
// its own, of a locker over a gatedBackend, and the fake clock it reads.
func newGatedLock(t *testing.T) (*heldLock, *gatedBackend, *testutil.Clock) {
	t.Helper()
	b := &gatedBackend{calls: make(chan refreshCall)}
	clock := testutil.NewClock(time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC))
	l := NewLocker("main", b, clock, Options{RetryInterval: time.Second})
	t.Cleanup(func() { _ = l.Close() })
	held, ok, err := l.TryAcquire(context.Background(), "job", 3*time.Second)
	testutil.NoError(t, err)
	testutil.Equal(t, "acquired", ok, true)
	return held.(*heldLock), b, clock
}

// refreshing runs the refresh of the lock for the ttl in a goroutine of
// its own, returning the channel of its error.
func refreshing(h *heldLock, ttl time.Duration) <-chan error {
	done := make(chan error, 1)
	go func() { done <- h.Refresh(context.Background(), ttl) }()
	return done
}

func Test_HeldLock_Refresh(t *testing.T) {
	t.Run("should not refresh the backend while another refresh is under way", func(t *testing.T) {
		h, b, _ := newGatedLock(t)
		first := refreshing(h, 10*time.Second)
		call := b.next(t)
		testutil.Equal(t, "ttl", call.ttl, 10*time.Second)

		ctx, cancel := context.WithCancel(context.Background())
		cancel() // the second refresh gives up waiting for the first one
		err := h.Refresh(ctx, time.Second)
		testutil.Error(t, err, lock.ErrStorage, "unable to refresh lock: lock storage failure: context canceled",
			map[string]any{lock.ErrorFieldID: "main", lock.ErrorFieldKey: "job"})
		testutil.Equal(t, "received", b.received.Load(), int32(1))

		call.reply <- true
		testutil.NoError(t, <-first)
	})

	t.Run("should hold the lock until the deadline of the refresh run last", func(t *testing.T) {
		h, b, clock := newGatedLock(t)
		first := refreshing(h, 10*time.Second)
		long := b.next(t)
		second := refreshing(h, time.Second)
		long.reply <- true
		testutil.NoError(t, <-first)
		short := b.next(t)
		testutil.Equal(t, "ttl", short.ttl, time.Second)
		short.reply <- true
		testutil.NoError(t, <-second)

		testutil.Eventually(t, "the watch of the lock", 5*time.Second, func() bool { return clock.Timers() == 1 })
		clock.Advance(time.Second) // the deadline of the last refresh
		select {
		case <-h.Lost():
		case <-time.After(5 * time.Second):
			t.Fatal("the lock is not lost at the deadline of the last refresh")
		}
	})
}
