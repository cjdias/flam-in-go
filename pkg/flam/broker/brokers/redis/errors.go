package redis

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the broker configuration, or its default,
	// does not hold a value of the expected type and range.
	ErrInvalidField = errors.New("invalid redis broker field")

	// ErrConnection is the error wrapped, along with the error of the
	// [github.com/cjdias/flam-in-go/pkg/flam.IRedisConnectionFactory], by
	// the error returned from the creator when the redis connection cannot
	// be taken from the factory, or when the container provides no
	// factory, as the redis bundle is not registered.
	ErrConnection = errors.New("unable to get redis broker connection")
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

// newErrConnection returns the error wrapping ErrConnection, joined with the cause,
// with the message and the ErrorFieldID and ErrorFieldConnection context fields.
func newErrConnection(
	message string,
	id string,
	connection string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrConnection, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldConnection, connection)
}
