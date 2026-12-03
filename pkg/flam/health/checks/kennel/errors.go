package kennel

import (
	"errors"
	"fmt"
	"strings"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the check configuration, or its default,
	// does not hold a value of the expected type: a kind read by
	// [github.com/cjdias/flam-in-go/pkg/flam/health.ParseKind], a list
	// of process ids and a bool.
	ErrInvalidField = errors.New("invalid kennel health check field")

	// ErrNoKennel is the error wrapped by the error returned from the
	// creator when the container provides no [flam.IKennel], as the
	// bundle of [github.com/cjdias/flam-in-go/pkg/flam/watchdog] is not
	// registered.
	ErrNoKennel = errors.New("no watchdog kennel")

	// ErrUnknownProcess is the error wrapped by the error returned from
	// the creator when the kennel holds no process of an id of its
	// processes field.
	ErrUnknownProcess = errors.New("unknown watchdog process")

	// ErrNotRunning is the error wrapped, along with the ids of the
	// processes, by the error of a check when processes it watches are
	// active in the kennel but not running.
	ErrNotRunning = errors.New("watchdog process not running")

	// ErrDraining is the error wrapped by the error of a check while the
	// kennel drains on a signal, unless its [ConfigFieldDraining] field
	// holds false.
	ErrDraining = errors.New("watchdog kennel draining")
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

// newErrNoKennel returns the error wrapping ErrNoKennel with the message
// and the ErrorFieldID context field.
func newErrNoKennel(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrNoKennel, message).
		With(ErrorFieldID, id)
}

// newErrUnknownProcess returns the error wrapping ErrUnknownProcess with
// the message and the ErrorFieldID and ErrorFieldProcess context fields.
func newErrUnknownProcess(
	message string,
	id string,
	process string,
) *flam.Error {
	return flam.NewWrappedError(ErrUnknownProcess, message).
		With(ErrorFieldID, id).
		With(ErrorFieldProcess, process)
}

// newErrNotRunning returns the error wrapping ErrNotRunning, joined with
// the ids of the stopped processes, with the message and the ErrorFieldID
// and ErrorFieldProcesses context fields.
func newErrNotRunning(
	message string,
	id string,
	stopped []string,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %s", ErrNotRunning, strings.Join(stopped, ", ")), message).
		With(ErrorFieldID, id).
		With(ErrorFieldProcesses, stopped)
}

// newErrDraining returns the error wrapping ErrDraining with the message
// and the ErrorFieldID context field.
func newErrDraining(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrDraining, message).
		With(ErrorFieldID, id)
}
