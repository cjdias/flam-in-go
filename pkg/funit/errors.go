package funit

import (
	"errors"
	"fmt"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrNilApp is the error wrapped by the error returned from
	// [NewRunner] when the application is nil.
	ErrNilApp = errors.New("nil funit application")

	// ErrNilTest is the error wrapped by the error returned from
	// [NewRunner] when the test is nil.
	ErrNilTest = errors.New("nil funit test")

	// ErrInvalidStage is the error wrapped by the error returned from Run
	// when a builder was given a stage function that is not a function, or
	// an empty id, held by [ErrorFieldStage].
	ErrInvalidStage = errors.New("invalid funit stage")

	// ErrRan is the error wrapped by the error returned from Run when the
	// runner ran already, as a run ends the processes of the application.
	ErrRan = errors.New("funit runner ran already")

	// ErrConfig is the error wrapped, along with its cause, by the error
	// returned from Run when a configuration file or values cannot be
	// added to the configuration of the application.
	ErrConfig = errors.New("unable to add funit configuration")

	// ErrProcess is the error wrapped, along with its cause, by the error
	// returned from Run when a watchdog process of the test cannot be
	// activated, such as without the watchdog bundle.
	ErrProcess = errors.New("unable to activate funit process")

	// ErrBoot is the error wrapped, along with the error of the
	// application, by the error returned from Run when the application
	// fails to boot.
	ErrBoot = errors.New("unable to boot funit application")

	// ErrStage is the error wrapped, along with its cause, by the error
	// returned from Run when a stage function fails, or cannot be invoked.
	ErrStage = errors.New("funit stage failed")

	// ErrRun is the error wrapped, along with the error of the
	// application, by the error returned from Run when the run of the
	// application fails.
	ErrRun = errors.New("funit application run failed")

	// ErrStartTimeout is the error wrapped by the error returned from Run
	// when the processes of the test do not run within the start timeout.
	ErrStartTimeout = errors.New("funit processes did not start in time")

	// ErrNotRunning is the error wrapped by the error returned from Run
	// when the run of the application ends before the processes of the
	// test ran, such as with the run of the kennel disabled, or a process
	// ending at once, held by [ErrorFieldProcess].
	ErrNotRunning = errors.New("funit processes ended before running")

	// ErrStopTimeout is the error wrapped by the error returned from Run
	// when the run of the application does not end within the stop timeout
	// once its kennel is closed. The teardown functions, the deactivation
	// of the processes and the removal of the configuration sources, all
	// going through the container the run still holds, are skipped then.
	ErrStopTimeout = errors.New("funit application did not stop in time")

	// ErrRollback is the error wrapped, along with its cause, by the error
	// returned from Run when the transaction of WithArrangeDatabase cannot
	// be rolled back, such as once committed by the test, so that the test
	// may have left its changes in the database.
	ErrRollback = errors.New("unable to roll back funit transaction")
)

// newErrNilApp returns the error wrapping ErrNilApp with the message.
func newErrNilApp(
	message string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilApp, message)
}

// newErrNilTest returns the error wrapping ErrNilTest with the message.
func newErrNilTest(
	message string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilTest, message)
}

// newErrInvalidStage returns the error wrapping ErrInvalidStage, joined
// with the cause, with the message and the ErrorFieldStage context field.
func newErrInvalidStage(
	message string,
	stage string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrInvalidStage, cause), message).
		With(ErrorFieldStage, stage)
}

// newErrRan returns the error wrapping ErrRan with the message.
func newErrRan(
	message string,
) *flam.Error {
	return flam.NewWrappedError(ErrRan, message)
}

// newErrConfig returns the error wrapping ErrConfig, joined with the cause,
// with the message and the ErrorFieldFile context field.
func newErrConfig(
	message string,
	file string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrConfig, cause), message).
		With(ErrorFieldFile, file)
}

// newErrProcess returns the error wrapping ErrProcess, joined with the
// cause, with the message and the ErrorFieldProcess context field.
func newErrProcess(
	message string,
	process string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrProcess, cause), message).
		With(ErrorFieldProcess, process)
}

// newErrBoot returns the error wrapping ErrBoot, joined with the cause,
// with the message.
func newErrBoot(
	message string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrBoot, cause), message)
}

// newErrStage returns the error wrapping ErrStage, joined with the cause,
// with the message and the ErrorFieldStage context field.
func newErrStage(
	message string,
	stage string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrStage, cause), message).
		With(ErrorFieldStage, stage)
}

// newErrRun returns the error wrapping ErrRun, joined with the cause, with
// the message.
func newErrRun(
	message string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRun, cause), message)
}

// newErrStartTimeout returns the error wrapping ErrStartTimeout with the
// message and the ErrorFieldTimeout context field.
func newErrStartTimeout(
	message string,
	timeout time.Duration,
) *flam.Error {
	return flam.NewWrappedError(ErrStartTimeout, message).
		With(ErrorFieldTimeout, timeout)
}

// newErrNotRunning returns the error wrapping ErrNotRunning with the
// message and the ErrorFieldProcess context field.
func newErrNotRunning(
	message string,
	processes []string,
) *flam.Error {
	return flam.NewWrappedError(ErrNotRunning, message).
		With(ErrorFieldProcess, processes)
}

// newErrStopTimeout returns the error wrapping ErrStopTimeout with the
// message and the ErrorFieldTimeout context field.
func newErrStopTimeout(
	message string,
	timeout time.Duration,
) *flam.Error {
	return flam.NewWrappedError(ErrStopTimeout, message).
		With(ErrorFieldTimeout, timeout)
}

// newErrRollback returns the error wrapping ErrRollback, joined with the
// cause, with the message.
func newErrRollback(
	message string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRollback, cause), message)
}
