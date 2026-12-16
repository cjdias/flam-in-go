package memory

import (
	"errors"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the store configuration, or its default,
	// does not hold a value of the expected type and range: a maximum
	// number of buckets of 1 or more.
	ErrInvalidField = errors.New("invalid memory rate limit store field")

	// ErrClock is the error wrapped by the error returned from the creator
	// when no bundle provides the
	// [github.com/cjdias/flam-in-go/pkg/flam.IClock].
	ErrClock = errors.New("unable to get memory rate limit store clock")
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
