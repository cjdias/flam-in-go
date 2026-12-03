package http

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the check configuration, or its default,
	// does not hold a value of the expected type: a kind read by
	// [github.com/cjdias/flam-in-go/pkg/flam/health.ParseKind], a URL,
	// absolute without client, a client id, statuses from 100 to 599, the
	// lowest first, and a non-negative duration.
	ErrInvalidField = errors.New("invalid http health check field")

	// ErrNoFactory is the error wrapped by the error returned from the
	// creator when a client is set but the container provides no
	// [flam.IClientFactory], as the bundle of
	// [github.com/cjdias/flam-in-go/pkg/flam/client] is not registered.
	ErrNoFactory = errors.New("no client factory")

	// ErrUnknownClient is the error wrapped by the error returned from the
	// creator when the client factory has no client of the id.
	ErrUnknownClient = errors.New("unknown client")

	// ErrClient is the error wrapped, along with the error of the client
	// factory, by the error of a check when the client cannot be taken.
	ErrClient = errors.New("unable to get client")

	// ErrRequest is the error wrapped, along with the error of the
	// request, by the error of a check when the request fails, such as
	// when the server cannot be reached or does not answer in time.
	ErrRequest = errors.New("unable to request http health check url")

	// ErrStatus is the error wrapped, along with the status, by the error
	// of a check when the status of the response is out of its range.
	ErrStatus = errors.New("unhealthy http status")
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

// newErrNoFactory returns the error wrapping ErrNoFactory with the message
// and the ErrorFieldID context field.
func newErrNoFactory(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrNoFactory, message).
		With(ErrorFieldID, id)
}

// newErrUnknownClient returns the error wrapping ErrUnknownClient with the
// message and the ErrorFieldID and ErrorFieldClient context fields.
func newErrUnknownClient(
	message string,
	id string,
	client string,
) *flam.Error {
	return flam.NewWrappedError(ErrUnknownClient, message).
		With(ErrorFieldID, id).
		With(ErrorFieldClient, client)
}

// newErrClient returns the error wrapping ErrClient, joined with the
// cause, with the message and the ErrorFieldID and ErrorFieldClient
// context fields.
func newErrClient(
	message string,
	id string,
	client string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrClient, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldClient, client)
}

// newErrRequest returns the error wrapping ErrRequest, joined with the
// cause, with the message and the ErrorFieldID and ErrorFieldURL context
// fields.
func newErrRequest(
	message string,
	id string,
	url string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRequest, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldURL, url)
}

// newErrRequestClient returns the error wrapping ErrRequest, joined with
// the cause, with the message and the ErrorFieldID, ErrorFieldClient and
// ErrorFieldURL context fields.
func newErrRequestClient(
	message string,
	id string,
	client string,
	url string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRequest, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldClient, client).
		With(ErrorFieldURL, url)
}

// newErrStatus returns the error wrapping ErrStatus, joined with the
// status, with the message and the ErrorFieldID, ErrorFieldURL and
// ErrorFieldStatus context fields.
func newErrStatus(
	message string,
	id string,
	url string,
	status int,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %d", ErrStatus, status), message).
		With(ErrorFieldID, id).
		With(ErrorFieldURL, url).
		With(ErrorFieldStatus, status)
}
