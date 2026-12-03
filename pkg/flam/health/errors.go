package health

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrNilCheck is the error wrapped by the error returned from Add,
	// when the check is nil, and from [NewCheck], when the function is.
	ErrNilCheck = errors.New("nil health check")

	// ErrInvalidID is the error wrapped by the error returned from Add and
	// [NewCheck] for an empty check id.
	ErrInvalidID = errors.New("invalid health check id")

	// ErrInvalidKind is the error wrapped by the error returned from Add
	// and [NewCheck] for a kind other than [flam.HealthLiveness],
	// [flam.HealthReadiness] and [flam.HealthBoth], held by
	// [ErrorFieldKind].
	ErrInvalidKind = errors.New("invalid health check kind")

	// ErrDuplicateCheck is the error wrapped by the error returned from
	// Add when the registry holds a check of the id already.
	ErrDuplicateCheck = errors.New("health check id already in use")

	// ErrInvalidField is the error wrapped by the error of the container
	// when the registry cannot be created, as the value at
	// [TimeoutConfigPath] or [CacheConfigPath] is not a non-negative
	// duration, the path being held by [ErrorFieldField].
	ErrInvalidField = errors.New("invalid health field")

	// ErrCheck is the error wrapped, along with the error of the
	// [flam.IHealthCheckFactory], or of Add, by the error returned from
	// the boot of the bundle when a check cannot be added to the
	// registry.
	ErrCheck = errors.New("unable to add health check")

	// ErrTimeout is the error wrapped by the error reported for a check
	// still running once the timeout of the registry elapsed.
	ErrTimeout = errors.New("health check timed out")

	// ErrPanic is the error wrapped, along with the value it panicked
	// with, by the error reported for a check that panicked.
	ErrPanic = errors.New("health check panicked")
)

// newErrNilCheck returns the error wrapping ErrNilCheck with the message
// and the ErrorFieldID context field.
func newErrNilCheck(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilCheck, message).
		With(ErrorFieldID, id)
}

// newErrInvalidID returns the error wrapping ErrInvalidID with the message
// and the ErrorFieldID context field.
func newErrInvalidID(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidID, message).
		With(ErrorFieldID, id)
}

// newErrInvalidKind returns the error wrapping ErrInvalidKind with the
// message and the ErrorFieldID and ErrorFieldKind context fields.
func newErrInvalidKind(
	message string,
	id string,
	kind int,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidKind, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKind, kind)
}

// newErrDuplicateCheck returns the error wrapping ErrDuplicateCheck with
// the message and the ErrorFieldID context field.
func newErrDuplicateCheck(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrDuplicateCheck, message).
		With(ErrorFieldID, id)
}

// newErrInvalidField returns the error wrapping ErrInvalidField with the
// message and the ErrorFieldField context field.
func newErrInvalidField(
	message string,
	field string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidField, message).
		With(ErrorFieldField, field)
}

// newErrCheck returns the error wrapping ErrCheck, joined with the cause,
// with the message and the ErrorFieldID context field.
func newErrCheck(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrCheck, cause), message).
		With(ErrorFieldID, id)
}

// newErrTimeout returns the error wrapping ErrTimeout with the message and
// the ErrorFieldID context field.
func newErrTimeout(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrTimeout, message).
		With(ErrorFieldID, id)
}

// newErrPanic returns the error wrapping ErrPanic, joined with the value
// the check of the id panicked with when an error, with the message and
// the ErrorFieldID and ErrorFieldPanic context fields.
func newErrPanic(
	message string,
	id string,
	value any,
) *flam.Error {
	sentinel := fmt.Errorf("%w: %v", ErrPanic, value)
	if err, ok := value.(error); ok {
		sentinel = fmt.Errorf("%w: %w", ErrPanic, err)
	}
	return flam.NewWrappedError(sentinel, message).
		With(ErrorFieldID, id).
		With(ErrorFieldPanic, value)
}
