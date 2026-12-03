package env

import (
	"errors"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the store configuration, or its default,
	// does not hold a value of the expected type: a string prefix.
	ErrInvalidField = errors.New("invalid env secret store field")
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

// newErrInvalidKey returns the error wrapping secrets.ErrInvalidKey with
// the message and the ErrorFieldID and ErrorFieldKey context fields.
func newErrInvalidKey(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(secrets.ErrInvalidKey, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key)
}

// newErrNotFound returns the error wrapping secrets.ErrNotFound with the
// message and the ErrorFieldID and ErrorFieldKey context fields, and the
// ErrorFieldVariable one when the variable is not empty.
func newErrNotFound(
	message string,
	id string,
	key string,
	variable string,
) *flam.Error {
	e := flam.NewWrappedError(secrets.ErrNotFound, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key)
	if variable != "" {
		e = e.With(ErrorFieldVariable, variable)
	}
	return e
}
