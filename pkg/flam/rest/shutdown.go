package rest

import (
	"context"
)

// WithShutdown returns a copy of the context holding the shutdown context
// of the server serving the request, done once the server starts shutting
// down, read by [ShutdownOf]. The servers set it on the context of every
// request, so that the handlers serving long lived responses, such as an
// [EventStream], which ends with it, end before the server waits for the
// requests under way to end, while the other requests keep a context that
// is not cancelled by the shutdown. A nil context stands for
// [context.Background].
func WithShutdown(
	ctx context.Context,
	shutdown context.Context,
) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, shutdownKey{}, shutdown)
}

// ShutdownOf returns the shutdown context held by the context, set by
// [WithShutdown], and whether it holds a non-nil one.
func ShutdownOf(
	ctx context.Context,
) (context.Context, bool) {
	if ctx == nil {
		return nil, false
	}
	shutdown, ok := ctx.Value(shutdownKey{}).(context.Context)
	return shutdown, ok
}

// shutdownKey is the key of the shutdown context in the context of the
// requests.
type shutdownKey struct{}
