package rest

import (
	"context"
	"testing"

	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

func Test_Detached(t *testing.T) {
	t.Run("should report no detached handler when none was", func(t *testing.T) {
		var nilCtx context.Context
		ctx, detached := rest.TrackDetached(nilCtx)
		if ctx == nil {
			t.Fatal("TrackDetached() returned a nil context")
		}
		testutil.Equal(t, "detached", detached() == nil, true)
	})

	t.Run("should do nothing when the context holds no tracker", func(t *testing.T) {
		var nilCtx context.Context
		testutil.NotPanics(t, "Detach() of a nil context", func() { rest.Detach(nilCtx, make(chan struct{})) })
		testutil.NotPanics(t, "Detach() of a bare context", func() { rest.Detach(context.Background(), make(chan struct{})) })
	})

	t.Run("should wait for every detached handler to end", func(t *testing.T) {
		ctx, detached := rest.TrackDetached(context.Background())
		first, second := make(chan struct{}), make(chan struct{})
		rest.Detach(ctx, first)
		rest.Detach(context.WithValue(ctx, detachedTestKey{}, 1), second)

		running := detached()
		close(first)
		select {
		case <-running:
			t.Fatal("the handlers were taken for ended before the second one")
		default:
		}
		close(second)
		<-running
	})

	t.Run("should report a detached handler to the trackers it was set under only", func(t *testing.T) {
		outer, outerDetached := rest.TrackDetached(context.Background())
		inner, innerDetached := rest.TrackDetached(outer)
		sibling, _ := rest.TrackDetached(outer)
		done, never := make(chan struct{}), make(chan struct{})
		rest.Detach(inner, done)
		rest.Detach(sibling, never)

		outerRunning, innerRunning := outerDetached(), innerDetached()
		if outerRunning == nil || innerRunning == nil {
			t.Fatal("the detached handler was not reported to the outer and inner trackers")
		}
		close(done)
		// the inner tracker does not wait for the handler of its sibling
		<-innerRunning
		select {
		case <-outerRunning:
			t.Fatal("the outer tracker did not wait for the handler of the sibling")
		default:
		}
		close(never)
		<-outerRunning
	})
}

// detachedTestKey is the key of a value wrapping the context of a tracker.
type detachedTestKey struct{}
