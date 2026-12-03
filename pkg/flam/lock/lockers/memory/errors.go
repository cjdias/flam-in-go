package memory

import (
	"errors"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/lock"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the locker configuration, or its default,
	// does not hold a value of the expected type and range.
	ErrInvalidField = errors.New("invalid memory locker field")

	// ErrClock is the error wrapped by the error returned from the creator
	// when no bundle provides the
	// [github.com/cjdias/flam-in-go/pkg/flam.IClock].
	ErrClock = errors.New("unable to get memory locker clock")
)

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
