package redis

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the store configuration, or its default,
	// does not hold a value of the expected type and range.
	ErrInvalidField = errors.New("invalid redis rate limit store field")

	// ErrConnection is the error wrapped, along with the error of the
	// [github.com/cjdias/flam-in-go/pkg/flam.IRedisConnectionFactory], by
	// the error returned from the creator when the redis connection cannot
	// be taken from the factory, or when the container provides no
	// factory, as the redis bundle is not registered.
	ErrConnection = errors.New("unable to get redis rate limit store connection")

	// ErrClock is the error wrapped by the error returned from the creator
	// when no bundle provides the
	// [github.com/cjdias/flam-in-go/pkg/flam.IClock].
	ErrClock = errors.New("unable to get redis rate limit store clock")
)

// Causes of the errors of the creator and the backend.
var (
	// errNoFactory is the cause of the ErrConnection errors when the
	// container provides no connection factory.
	errNoFactory = errors.New("no redis connection factory, register the redis bundle")

	// errReply is the cause of the ratelimit.ErrStorage errors when the
	// take script replies with an unexpected value.
	errReply = errors.New("unexpected rate limit script reply")
)

// newErrInvalidField returns the error wrapping ErrInvalidField with the
// message and the ratelimit.ErrorFieldID and ErrorFieldField context
// fields.
func newErrInvalidField(
	message string,
	id string,
	field string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidField, message).
		With(ratelimit.ErrorFieldID, id).
		With(ErrorFieldField, field)
}

// newErrClock returns the error wrapping ErrClock with the message and the
// ratelimit.ErrorFieldID context field.
func newErrClock(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrClock, message).
		With(ratelimit.ErrorFieldID, id)
}

// newErrConnection returns the error wrapping ErrConnection, joined with
// the cause, with the message and the ratelimit.ErrorFieldID and
// ErrorFieldConnection context fields.
func newErrConnection(
	message string,
	id string,
	connection string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrConnection, cause), message).
		With(ratelimit.ErrorFieldID, id).
		With(ErrorFieldConnection, connection)
}
