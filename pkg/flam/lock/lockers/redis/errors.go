package redis

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/lock"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the locker configuration, or its default,
	// does not hold a value of the expected type and range.
	ErrInvalidField = errors.New("invalid redis locker field")

	// ErrConnection is the error wrapped, along with the error of the
	// [github.com/cjdias/flam-in-go/pkg/flam.IRedisConnectionFactory], by
	// the error returned from the creator when the redis connection cannot
	// be taken from the factory, or when the container provides no
	// factory, as the redis bundle is not registered.
	ErrConnection = errors.New("unable to get redis locker connection")

	// ErrClock is the error wrapped by the error returned from the creator
	// when no bundle provides the
	// [github.com/cjdias/flam-in-go/pkg/flam.IClock].
	ErrClock = errors.New("unable to get redis locker clock")
)

// errNoFactory is the cause of the ErrConnection errors when the container
// provides no connection factory.
var errNoFactory = errors.New("no redis connection factory, register the redis bundle")

// newErrInvalidField returns the error wrapping ErrInvalidField with the
// message and the lock.ErrorFieldID and ErrorFieldField context fields.
func newErrInvalidField(
	message string,
	id string,
	field string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidField, message).
		With(lock.ErrorFieldID, id).
		With(ErrorFieldField, field)
}

// newErrClock returns the error wrapping ErrClock with the message and the
// lock.ErrorFieldID context field.
func newErrClock(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrClock, message).
		With(lock.ErrorFieldID, id)
}

// newErrConnection returns the error wrapping ErrConnection, joined with the
// cause, with the message and the lock.ErrorFieldID and ErrorFieldConnection
// context fields.
func newErrConnection(
	message string,
	id string,
	connection string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrConnection, cause), message).
		With(lock.ErrorFieldID, id).
		With(ErrorFieldConnection, connection)
}
