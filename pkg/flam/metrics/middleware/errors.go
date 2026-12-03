package middleware

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the middleware configuration, or its
	// default, does not hold a value of the expected type: a namespace
	// string, a non-empty list of increasing buckets and a bool
	// code_class.
	ErrInvalidField = errors.New("invalid metrics rest middleware field")

	// ErrMissingRegisterer is the error wrapped by the error returned from
	// the creator when the container provides no Prometheus registerer.
	ErrMissingRegisterer = errors.New("metrics registerer not provided by the container")

	// ErrRegister is the error wrapped, along with the error of the
	// registerer, by the error returned from the creator when the metrics
	// cannot be registered, such as when their namespace is not a valid
	// metric name, when other metrics of the same names are registered,
	// or when the duration histogram of the namespace is registered
	// already with other buckets.
	ErrRegister = errors.New("unable to register metrics rest middleware metrics")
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

// newErrMissingRegisterer returns the error wrapping ErrMissingRegisterer
// with the message and the ErrorFieldID context field.
func newErrMissingRegisterer(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrMissingRegisterer, message).
		With(ErrorFieldID, id)
}

// newErrRegister returns the error wrapping ErrRegister, joined with the
// cause, with the message and the ErrorFieldID context field.
func newErrRegister(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRegister, cause), message).
		With(ErrorFieldID, id)
}
