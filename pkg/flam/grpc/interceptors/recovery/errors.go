package recovery

import (
	"errors"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the interceptor configuration, or its
	// default, does not hold a value of the expected type: a non-empty
	// channel and a level.
	ErrInvalidField = errors.New("invalid recovery grpc interceptor field")

	// ErrMissingLogger is the error wrapped by the error returned from the
	// creator when the container provides no [flam.ILogger].
	ErrMissingLogger = errors.New("logger not provided by the container")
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

// newErrMissingLogger returns the error wrapping ErrMissingLogger with the
// message and the ErrorFieldID context field.
func newErrMissingLogger(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrMissingLogger, message).
		With(ErrorFieldID, id)
}
