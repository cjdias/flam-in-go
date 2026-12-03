package rest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

func Test_Shutdown(t *testing.T) {
	t.Run("should hold no shutdown context in a nil or bare context", func(t *testing.T) {
		var nilCtx context.Context
		shutdown, ok := rest.ShutdownOf(nilCtx)
		testutil.Equal(t, "nil shutdown", shutdown, nil)
		testutil.Equal(t, "nil ok", ok, false)

		shutdown, ok = rest.ShutdownOf(context.Background())
		testutil.Equal(t, "bare shutdown", shutdown, nil)
		testutil.Equal(t, "bare ok", ok, false)
	})

	t.Run("should return the shutdown context set", func(t *testing.T) {
		shutting, signal := context.WithCancel(context.Background())
		defer signal()
		shutdown, ok := rest.ShutdownOf(rest.WithShutdown(context.Background(), shutting))
		testutil.Equal(t, "ok", ok, true)
		testutil.Equal(t, "shutdown", shutdown, shutting)
	})

	t.Run("should take a nil context for the background one", func(t *testing.T) {
		var nilCtx context.Context
		ctx := rest.WithShutdown(nilCtx, context.Background())
		_, ok := rest.ShutdownOf(ctx)
		testutil.Equal(t, "ok", ok, true)
		testutil.Equal(t, "not done", ctx.Err(), nil)
	})

	t.Run("should take a nil shutdown context for none", func(t *testing.T) {
		var nilShutdown context.Context
		_, ok := rest.ShutdownOf(rest.WithShutdown(context.Background(), nilShutdown))
		testutil.Equal(t, "ok", ok, false)
	})
}

func Test_EventStream_Shutdown(t *testing.T) {
	// stream returns the event stream of a request of the context holding
	// the shutdown context.
	stream := func(t *testing.T, ctx context.Context, shutdown context.Context) *rest.EventStream {
		t.Helper()
		req := httptest.NewRequestWithContext(rest.WithShutdown(ctx, shutdown), http.MethodGet, "/events", nil)
		s, err := rest.NewEventStream(newStreamWriter(), req)
		testutil.NoError(t, err)
		return s
	}

	t.Run("should be done once the server starts shutting down", func(t *testing.T) {
		shutting, signal := context.WithCancel(context.Background())
		s := stream(t, context.Background(), shutting)
		select {
		case <-s.Done():
			t.Fatal("Done() closed before the shutdown")
		default:
		}

		signal()
		<-s.Done()
		testutil.Error(t, s.Send("", "", "late"), rest.ErrStreamDone,
			"unable to stream rest event: rest event stream done: context canceled", map[string]any{})
	})

	t.Run("should be done once its request ends, whatever the shutdown", func(t *testing.T) {
		shutting, signal := context.WithCancel(context.Background())
		defer signal()
		ctx, cancel := context.WithCancel(context.Background())
		s := stream(t, ctx, shutting)
		cancel()
		<-s.Done()
		testutil.Equal(t, "shutdown not done", shutting.Err(), nil)
	})
}
