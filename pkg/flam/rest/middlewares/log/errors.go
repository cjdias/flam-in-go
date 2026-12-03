package log

import (
	"errors"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the middleware configuration, or its
	// default, does not hold a value of the expected type: a non-empty
	// channel, levels, a bool parse_json, an int max_body of 0 or more,
	// and lists of header and query parameter names.
	ErrInvalidField = errors.New("invalid log rest middleware field")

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
