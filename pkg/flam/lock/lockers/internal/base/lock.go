package base

import (
	"context"
	"sync"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// heldLock is the [flam.ILock] acquired by a locker, watched by a
// goroutine of its own, which refreshes it when the locker auto refreshes
// its locks, and ends it once its ttl elapsed, until it ends.
type heldLock struct {
	locker *locker
	key    string
	token  string
	fence  int64

	ctx    context.Context // of the automatic refreshes, done once ended
	cancel context.CancelFunc
	once   sync.Once     // ends the lock
	lost   chan struct{} // closed once ended
	wake   chan struct{} // tells the watch the ttl changed, buffered

	// refreshing is held, as a semaphore of one, by a refresh from the
	// call of the backend to the prolonging of the deadline, so that the
	// deadline is always that of the refresh the backend ran last, as
	// concurrent refreshes may be answered in any order
	refreshing chan struct{}

	mu       sync.Mutex // guards the fields below
	ttl      time.Duration
	deadline time.Time
}

// compile time check that *heldLock implements ILock
var _ flam.ILock = (*heldLock)(nil)

func (h *heldLock) Key() string {
	return h.key
}

func (h *heldLock) Token() string {
	return h.token
}

func (h *heldLock) Fence() int64 {
	return h.fence
}

func (h *heldLock) Lost() <-chan struct{} {
	return h.lost
}

func (h *heldLock) Refresh(
	ctx context.Context,
	ttl time.Duration,
) error {
	switch {
	case ttl < time.Millisecond:
		return newErrInvalidTTL(lockRefreshMessage, h.locker.id, h.key)
	case h.ended():
		return newErrNotHeld(lockRefreshMessage, h.locker.id, h.key)
	}

	ctx = orBackground(ctx)
	select {
	case h.refreshing <- struct{}{}:
		defer func() { <-h.refreshing }()
	case <-h.lost: // reported below
	case <-ctx.Done():
		return newErrStorage(lockRefreshMessage, h.locker.id, h.key, ctx.Err())
	}
	if h.ended() { // while waiting for a refresh under way, or since
		return newErrNotHeld(lockRefreshMessage, h.locker.id, h.key)
	}

	start := h.locker.clock.Now()
	ok, err := h.locker.backend.Refresh(ctx, h.key, h.token, ttl)
	switch {
	case err != nil:
		return newErrStorage(lockRefreshMessage, h.locker.id, h.key, err)
	case !ok:
		h.end()
		return newErrNotHeld(lockRefreshMessage, h.locker.id, h.key)
	}
	h.prolong(start, ttl)
	select {
	case h.wake <- struct{}{}:
	default: // a wake is pending already
	}
	return nil
}

func (h *heldLock) Release(
	ctx context.Context,
) error {
	ok, err := h.locker.backend.Release(orBackground(ctx), h.key, h.token)
	h.end() // even on a failure, the key then expiring by its ttl
	if err != nil {
		return newErrStorage(lockReleaseMessage, h.locker.id, h.key, err)
	}
	if !ok {
		return newErrNotHeld(lockReleaseMessage, h.locker.id, h.key)
	}
	return nil
}

// Messages of the errors returned by the lock methods.
const (
	lockRefreshMessage = "unable to refresh lock"
	lockReleaseMessage = "unable to release lock"
)

// newHeldLock returns the lock of the key acquired by the locker under the
// token, with the fence, for the ttl, held until the deadline.
func newHeldLock(
	l *locker,
	key string,
	token string,
	fence int64,
	ttl time.Duration,
	deadline time.Time,
) *heldLock {
	ctx, cancel := context.WithCancel(context.Background())
	return &heldLock{
		locker:     l,
		key:        key,
		token:      token,
		fence:      fence,
		ctx:        ctx,
		cancel:     cancel,
		lost:       make(chan struct{}),
		wake:       make(chan struct{}, 1),
		refreshing: make(chan struct{}, 1),
		ttl:        ttl,
		deadline:   deadline,
	}
}

// watch runs the steps of the lock until it ends.
func (h *heldLock) watch() {
	for h.step() {
	}
}

// step waits for the next automatic refresh, when due before the
// deadline, or else for the deadline, and runs it, unless the ttl changed
// or the lock ended meanwhile, reporting whether the lock may still be
// held.
func (h *heldLock) step() bool {
	h.mu.Lock()
	ttl, deadline := h.ttl, h.deadline
	h.mu.Unlock()

	wait := h.locker.clock.Until(deadline)
	refresh := h.locker.options.AutoRefresh && ttl/3 < wait
	if refresh {
		wait = ttl / 3
	}
	timer := h.locker.clock.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-h.lost:
		return false
	case <-h.wake:
		return true
	case <-timer.C():
	}

	if refresh {
		return h.autoRefresh()
	}
	return !h.expire()
}

// autoRefresh refreshes the lock for its ttl, as last set, ending it when
// the backend no longer holds it, and reports whether it may still be
// held. A refresh failing on an error of the backend is tried again at the
// next step. The refresh runs until the deadline of the lock at most,
// waiting first for a refresh under way, after which it leaves the next
// step to refresh the lock when that one prolonged it: once reached, the
// lock ends, even when the backend did not answer, as the key may then be
// held by another.
func (h *heldLock) autoRefresh() bool {
	h.mu.Lock()
	ttl, deadline := h.ttl, h.deadline
	h.mu.Unlock()

	ctx, cancel := context.WithTimeout(h.ctx, h.locker.clock.Until(deadline))
	defer cancel()
	select {
	case h.refreshing <- struct{}{}:
		defer func() { <-h.refreshing }()
	case <-ctx.Done(): // the deadline is reached, or the lock ended
		h.end()
		return false
	}

	h.mu.Lock()
	prolonged := !h.deadline.Equal(deadline) // by the refresh waited for
	h.mu.Unlock()
	if prolonged {
		return true
	}
	start := h.locker.clock.Now()
	done := make(chan refreshResult, 1) // never blocks a refresh answering late
	go func() {
		ok, err := h.locker.backend.Refresh(ctx, h.key, h.token, ttl)
		done <- refreshResult{ok: ok, err: err}
	}()

	var result refreshResult
	select {
	case result = <-done:
	case <-ctx.Done(): // the deadline is reached, or the lock ended
		result.err = ctx.Err()
	}
	switch {
	case result.err == nil && result.ok:
		h.prolong(start, ttl)
		return true
	case result.err == nil || ctx.Err() != nil:
		h.end()
		return false
	}
	return true
}

// refreshResult is the answer of the backend to a refresh.
type refreshResult struct {
	ok  bool
	err error
}

// expire ends the lock when its deadline is reached, as a refresh may have
// moved it meanwhile, and reports whether it did.
func (h *heldLock) expire() bool {
	h.mu.Lock()
	due := !h.locker.clock.Now().Before(h.deadline)
	h.mu.Unlock()
	if due {
		h.end()
	}
	return due
}

// prolong sets the ttl of the lock, held until the ttl elapsed from the
// start of its refresh.
func (h *heldLock) prolong(
	start time.Time,
	ttl time.Duration,
) {
	h.mu.Lock()
	h.ttl, h.deadline = ttl, start.Add(ttl)
	h.mu.Unlock()
}

// end ends the lock, once: it stops its automatic refreshes, closes its
// lost channel and removes it from the locks of its locker.
func (h *heldLock) end() {
	h.once.Do(func() {
		h.cancel()
		close(h.lost)
		h.locker.forget(h)
	})
}

// ended reports whether the lock ended.
func (h *heldLock) ended() bool {
	select {
	case <-h.lost:
		return true
	default:
		return false
	}
}
