package base

import (
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
)

// newErrInvalidKey returns the error wrapping ratelimit.ErrInvalidKey with
// the message and the ratelimit.ErrorFieldID and ratelimit.ErrorFieldKey
// context fields.
func newErrInvalidKey(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(ratelimit.ErrInvalidKey, message).
		With(ratelimit.ErrorFieldID, id).
		With(ratelimit.ErrorFieldKey, key)
}

// newErrInvalidLimit returns the error wrapping ratelimit.ErrInvalidLimit
// with the message and the ratelimit.ErrorFieldID and
// ratelimit.ErrorFieldKey context fields.
func newErrInvalidLimit(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(ratelimit.ErrInvalidLimit, message).
		With(ratelimit.ErrorFieldID, id).
		With(ratelimit.ErrorFieldKey, key)
}

// newErrStorage returns the error wrapping ratelimit.ErrStorage, joined
// with the cause, with the message and the ratelimit.ErrorFieldID and
// ratelimit.ErrorFieldKey context fields.
func newErrStorage(
	message string,
	id string,
	key string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ratelimit.ErrStorage, cause), message).
		With(ratelimit.ErrorFieldID, id).
		With(ratelimit.ErrorFieldKey, key)
}
