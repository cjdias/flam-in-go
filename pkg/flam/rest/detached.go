package rest

import (
	"context"
	"slices"
	"sync"
)

// TrackDetached returns a copy of the context in which the middlewares
// listed after the caller report, by [Detach], the handlers still running
// once their request is answered, such as the timeout middleware of
// [github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/timeout]
// answering with a 503 once its timeout passed while the handler runs on,
// along with the function returning the channel closed once every handler
// reported so far ends, or nil when none was. It lets a middleware
// holding a resource for the time of the handler, such as the idempotency
// middleware of
// [github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/idempotency]
// locking the key of the request, hold it until the handler really ends,
// rather than until its request is answered. The trackers nest: a handler
// reported in the context of a tracker is reported to the trackers it was
// set under too. A nil context stands for [context.Background].
func TrackDetached(
	ctx context.Context,
) (context.Context, func() <-chan struct{}) {
	if ctx == nil {
		ctx = context.Background()
	}
	parent, _ := ctx.Value(detachedKey{}).(*detachedTracker)
	tracker := &detachedTracker{parent: parent}
	return context.WithValue(ctx, detachedKey{}, tracker), tracker.wait
}

// Detach reports to the trackers of the context, set by [TrackDetached],
// that the handler serving its request runs on until done is closed,
// although the request is answered. It does nothing when the context holds
// no tracker.
func Detach(
	ctx context.Context,
	done <-chan struct{},
) {
	if ctx == nil {
		return
	}
	tracker, _ := ctx.Value(detachedKey{}).(*detachedTracker)
	for ; tracker != nil; tracker = tracker.parent {
		tracker.add(done)
	}
}

// detachedKey is the key of the detached handler tracker in the context
// of the requests.
type detachedKey struct{}

// detachedTracker holds the channels closed once the handlers reported
// detached end, along with the tracker it was set under, if any.
type detachedTracker struct {
	parent *detachedTracker
	mu     sync.Mutex
	done   []<-chan struct{}
}

// add records the channel closed once a handler reported detached ends.
func (t *detachedTracker) add(
	done <-chan struct{},
) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.done = append(t.done, done)
}

// wait returns the channel closed once every handler reported detached so
// far ends, or nil when none was.
func (t *detachedTracker) wait() <-chan struct{} {
	t.mu.Lock()
	done := slices.Clone(t.done)
	t.mu.Unlock()
	if len(done) == 0 {
		return nil
	}
	all := make(chan struct{})
	go func() {
		defer close(all)
		for _, d := range done {
			<-d
		}
	}()
	return all
}
