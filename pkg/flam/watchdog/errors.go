package watchdog

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrNilProcess is the error wrapped by the error returned from Add
	// when the process is nil.
	ErrNilProcess = errors.New("nil watchdog process")

	// ErrInvalidID is the error wrapped by the error returned from Add
	// for an empty id, and when the kennel is created for a process of
	// [ProcessGroup] whose id is empty or holds a dot, which would make it
	// a nested path of the configuration.
	ErrInvalidID = errors.New("invalid watchdog process id")

	// ErrIDMismatch is the error wrapped by the error returned from Add
	// when the id of the process is not the id it is added under.
	ErrIDMismatch = errors.New("watchdog process id mismatch")

	// ErrDuplicateProcess is the error wrapped by the error returned from
	// Add when the kennel holds a process of the id already.
	ErrDuplicateProcess = errors.New("watchdog process id already in use")

	// ErrUnknownProcess is the error wrapped by the error returned from
	// Activate and Deactivate when the kennel holds no process of the id.
	ErrUnknownProcess = errors.New("unknown watchdog process")

	// ErrRunning is the error wrapped by the error returned from Add,
	// Activate and Deactivate while the kennel runs its processes, as the
	// run would not take the change into account.
	ErrRunning = errors.New("watchdog kennel running")

	// ErrClosed is the error wrapped by the error returned from Add, and
	// from the run of the kennel, once the kennel is closed.
	ErrClosed = errors.New("watchdog kennel closed")

	// ErrLogger is the error wrapped, along with the error of the
	// [flam.IWatchdogLoggerAdaptorFactory], by the error returned from Add
	// when the logger adaptor cannot be taken from the factory.
	ErrLogger = errors.New("unable to get watchdog process logger")

	// ErrInvalidField is the error wrapped by the error returned when the
	// kennel is created, and so by the container, when the configuration
	// of a process of [ProcessGroup] is not a bag, or a field of it, or
	// its default, does not hold a value of the expected type: an active
	// bool and a logger string, or when the value at
	// [RestartDelayConfigPath] or [RestartMaxDelayConfigPath] is not a
	// non-negative duration, or the maximum is set shorter than the delay.
	ErrInvalidField = errors.New("invalid watchdog process field")

	// ErrPanic is the error wrapped, along with the value it panicked
	// with, by the error reported to the logger adaptor of a process when
	// it panics. It is not returned from the run of the kennel, as a
	// process panicking is run again, until the kennel is closed.
	ErrPanic = errors.New("watchdog process panicked")

	// ErrClose is the error wrapped, along with the error of the process,
	// by the errors returned from the closing of the kennel when a process
	// fails to close.
	ErrClose = errors.New("unable to close watchdog process")
)

// newErrNilProcess returns the error wrapping ErrNilProcess with the message
// and the ErrorFieldID context field.
func newErrNilProcess(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilProcess, message).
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

// newErrIDMismatch returns the error wrapping ErrIDMismatch with the message
// and the ErrorFieldID and ErrorFieldProcess context fields.
func newErrIDMismatch(
	message string,
	id string,
	process string,
) *flam.Error {
	return flam.NewWrappedError(ErrIDMismatch, message).
		With(ErrorFieldID, id).
		With(ErrorFieldProcess, process)
}

// newErrDuplicateProcess returns the error wrapping ErrDuplicateProcess with
// the message and the ErrorFieldID context field.
func newErrDuplicateProcess(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrDuplicateProcess, message).
		With(ErrorFieldID, id)
}

// newErrUnknownProcess returns the error wrapping ErrUnknownProcess with the
// message and the ErrorFieldID context field.
func newErrUnknownProcess(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrUnknownProcess, message).
		With(ErrorFieldID, id)
}

// newErrRunning returns the error wrapping ErrRunning with the message and
// the ErrorFieldID context field.
func newErrRunning(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrRunning, message).
		With(ErrorFieldID, id)
}

// newErrClosed returns the error wrapping ErrClosed with the message and the
// ErrorFieldID context field.
func newErrClosed(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrClosed, message).
		With(ErrorFieldID, id)
}

// newErrLogger returns the error wrapping ErrLogger, joined with the cause,
// with the message and the ErrorFieldID and ErrorFieldLogger context fields.
func newErrLogger(
	message string,
	id string,
	logger string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrLogger, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldLogger, logger)
}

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

// newErrClose returns the error wrapping ErrClose, joined with the cause,
// with the message and the ErrorFieldID context field.
func newErrClose(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrClose, cause), message).
		With(ErrorFieldID, id)
}

// newErrPanic returns the error wrapping ErrPanic, joined with the value
// the process of the id panicked with when an error, with the message and
// the ErrorFieldID, ErrorFieldPanic and ErrorFieldStack context fields.
func newErrPanic(
	message string,
	id string,
	value any,
	stack []byte,
) *flam.Error {
	sentinel := fmt.Errorf("%w: %v", ErrPanic, value)
	if err, ok := value.(error); ok {
		sentinel = fmt.Errorf("%w: %w", ErrPanic, err)
	}
	return flam.NewWrappedError(sentinel, message).
		With(ErrorFieldID, id).
		With(ErrorFieldPanic, value).
		With(ErrorFieldStack, string(stack))
}
