package mysql

import (
	"errors"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// ErrInvalidField is the error wrapped by the error returned from the
// creator when a field of the dialect configuration, or its default, does
// not hold a value of the expected type: a non-empty protocol, host,
// schema and username, a port between 1 and 65535, a password and a bag
// of parameters.
var ErrInvalidField = errors.New("invalid mysql database dialect field")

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
