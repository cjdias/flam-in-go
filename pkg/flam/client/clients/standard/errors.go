package standard

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the client configuration, or its default,
	// does not hold a value of the expected type: an absolute base URL,
	// unless empty, a bag of string headers, a breaker string, a
	// non-negative number of retries, non-negative durations, a maximum
	// retry delay not shorter than the retry delay, tracing and metrics
	// bools, a namespace string and a non-empty list of increasing
	// buckets.
	ErrInvalidField = errors.New("invalid standard client field")

	// ErrBreaker is the error wrapped, along with the error of the
	// [flam.IClientCircuitBreakerFactory], by the error returned from the
	// creator when the circuit breaker cannot be taken from the factory.
	ErrBreaker = errors.New("unable to get standard client circuit breaker")

	// ErrRegister is the error wrapped, along with the error of the
	// Prometheus registerer, by the error returned from the creator when
	// the metrics of the client cannot be registered, such as when its
	// namespace is not a valid metric name, when other metrics of the
	// same names are registered, or when the duration histogram of the
	// namespace is registered already with other buckets.
	ErrRegister = errors.New("unable to register standard client metrics")

	// ErrInvalidRequest is the error wrapped by the error returned from Do
	// when the request, or its URL, is nil, or its URL is not absolute
	// once resolved against the base URL, and from Request when the
	// request cannot be created, along with the error of its creation. The
	// request is not sent.
	ErrInvalidRequest = errors.New("invalid standard client request")

	// ErrOpen is the error wrapped by the error returned from Do and
	// Request when the circuit breaker of the client refuses the request,
	// or one of its retries, its circuit being open, or half open with its
	// trial requests under way. The request is not sent.
	ErrOpen = errors.New("standard client circuit open")

	// ErrRequest is the error wrapped, along with the error of the
	// [net/http] client, or of the context, by the error returned from Do
	// and Request when the request cannot be sent, or its response cannot
	// be read, such as when its context is done, its timeout elapses or
	// the server cannot be reached.
	ErrRequest = errors.New("unable to do standard client request")
)

// newErrInvalidField returns the error wrapping ErrInvalidField with the
// message and the ErrorFieldID and ErrorFieldField context fields.
func newErrInvalidField(
	message string,
	id string,
	field string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidField, message).
		With(ErrorFieldID, id).
		With(ErrorFieldField, field)
}

// newErrBreaker returns the error wrapping ErrBreaker, joined with the
// cause, with the message and the ErrorFieldID and ErrorFieldBreaker
// context fields.
func newErrBreaker(
	message string,
	id string,
	breaker string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrBreaker, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldBreaker, breaker)
}

// newErrRegister returns the error wrapping ErrRegister, joined with the
// cause, with the message and the ErrorFieldID context field.
func newErrRegister(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRegister, cause), message).
		With(ErrorFieldID, id)
}

// newErrInvalidRequest returns the error wrapping ErrInvalidRequest with
// the message and the ErrorFieldID context field, for a nil request or
// URL.
func newErrInvalidRequest(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidRequest, message).
		With(ErrorFieldID, id)
}

// newErrInvalidRequestURL returns the error wrapping ErrInvalidRequest,
// joined with the cause when not nil, with the message and the
// ErrorFieldID, ErrorFieldMethod and, unless the URL is empty,
// ErrorFieldURL context fields.
func newErrInvalidRequestURL(
	message string,
	id string,
	method string,
	url string,
	cause error,
) *flam.Error {
	err := ErrInvalidRequest
	if cause != nil {
		err = fmt.Errorf("%w: %w", ErrInvalidRequest, cause)
	}
	e := flam.NewWrappedError(err, message).
		With(ErrorFieldID, id).
		With(ErrorFieldMethod, method)
	if url != "" {
		e = e.With(ErrorFieldURL, url)
	}
	return e
}

// newErrOpen returns the error wrapping ErrOpen with the message and the
// ErrorFieldID, ErrorFieldMethod, ErrorFieldURL and ErrorFieldBreaker
// context fields.
func newErrOpen(
	message string,
	id string,
	method string,
	url string,
	breaker string,
) *flam.Error {
	return flam.NewWrappedError(ErrOpen, message).
		With(ErrorFieldID, id).
		With(ErrorFieldMethod, method).
		With(ErrorFieldURL, url).
		With(ErrorFieldBreaker, breaker)
}

// newErrRequest returns the error wrapping ErrRequest, joined with the
// cause, with the message and the ErrorFieldID, ErrorFieldMethod and
// ErrorFieldURL context fields.
func newErrRequest(
	message string,
	id string,
	method string,
	url string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRequest, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldMethod, method).
		With(ErrorFieldURL, url)
}
