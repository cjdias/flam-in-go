package base

import (
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/lock"
)

// newErrInvalidKey returns the error wrapping lock.ErrInvalidKey with the
// message and the lock.ErrorFieldID and lock.ErrorFieldKey context fields.
func newErrInvalidKey(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(lock.ErrInvalidKey, message).
		With(lock.ErrorFieldID, id).
		With(lock.ErrorFieldKey, key)
}

// newErrInvalidTTL returns the error wrapping lock.ErrInvalidTTL with the
// message and the lock.ErrorFieldID and lock.ErrorFieldKey context fields.
func newErrInvalidTTL(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(lock.ErrInvalidTTL, message).
		With(lock.ErrorFieldID, id).
		With(lock.ErrorFieldKey, key)
}

// newErrClosed returns the error wrapping lock.ErrClosed with the message
// and the lock.ErrorFieldID and lock.ErrorFieldKey context fields.
func newErrClosed(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(lock.ErrClosed, message).
		With(lock.ErrorFieldID, id).
		With(lock.ErrorFieldKey, key)
}

// newErrNotAcquired returns the error wrapping lock.ErrNotAcquired, joined
// with the cause, with the message and the lock.ErrorFieldID and
// lock.ErrorFieldKey context fields.
func newErrNotAcquired(
	message string,
	id string,
	key string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", lock.ErrNotAcquired, cause), message).
		With(lock.ErrorFieldID, id).
		With(lock.ErrorFieldKey, key)
}

// newErrStorage returns the error wrapping lock.ErrStorage, joined with the
// cause, with the message and the lock.ErrorFieldID and lock.ErrorFieldKey
// context fields.
func newErrStorage(
	message string,
	id string,
	key string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", lock.ErrStorage, cause), message).
		With(lock.ErrorFieldID, id).
		With(lock.ErrorFieldKey, key)
}

// newErrNotHeld returns the error wrapping lock.ErrNotHeld with the message
// and the lock.ErrorFieldID and lock.ErrorFieldKey context fields.
func newErrNotHeld(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(lock.ErrNotHeld, message).
		With(lock.ErrorFieldID, id).
		With(lock.ErrorFieldKey, key)
}
