package middleware

import (
	"errors"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrMissingTracing is the error wrapped by the error returned from the
	// creator when the container provides no
	// [go.opentelemetry.io/otel/trace.TracerProvider] or no
	// [go.opentelemetry.io/otel/propagation.TextMapPropagator], as when
	// the bundle of [github.com/cjdias/flam-in-go/pkg/flam/tracing] is not
	// registered.
	ErrMissingTracing = errors.New("tracer provider or propagator not provided by the container")

	// ErrPanicked is the error recorded on the span of a request whose
	// handler panicked, the panic then going on.
	ErrPanicked = errors.New("rest handler panicked")
)

// newErrMissingTracing returns the error wrapping ErrMissingTracing with
// the message and the ErrorFieldID context field.
func newErrMissingTracing(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrMissingTracing, message).
		With(ErrorFieldID, id)
}
