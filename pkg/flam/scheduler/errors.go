package scheduler

import (
	"errors"
	"fmt"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidJob is the error wrapped by the error returned from the
	// provider of the scheduler process, and so by the container, when a
	// job of [JobGroup] is nil, or its id is empty or holds a dot, which
	// would make it a nested path of the configuration.
	ErrInvalidJob = errors.New("invalid scheduled job")

	// ErrDuplicateJob is the error wrapped by the error returned from the
	// provider of the scheduler process when two jobs of [JobGroup] have
	// the same id.
	ErrDuplicateJob = errors.New("scheduled job id already in use")

	// ErrInvalidField is the error wrapped by the error returned from the
	// provider of the scheduler process when the configuration of a job
	// is not a bag, or a field of it, or its default, does not hold a
	// value of the expected type, or holds an invalid one: an empty
	// schedule, a negative timeout, or a lock ttl under 1ms or shorter
	// than the timeout of the job.
	ErrInvalidField = errors.New("invalid scheduled job field")

	// ErrLocker is the error wrapped by the error returned from the
	// provider of the scheduler process when the locker of a singleton job
	// cannot be taken from the [flam.ILockerFactory], along with its
	// error, or when the container holds no ILockerFactory.
	ErrLocker = errors.New("unable to get scheduled job locker")

	// ErrRunning is the error wrapped by the error returned from the Run
	// method of the scheduler process when a run is under way already.
	ErrRunning = errors.New("scheduler running")

	// ErrClosed is the error wrapped by the error returned from the Run
	// method of the scheduler process once it is closed.
	ErrClosed = errors.New("scheduler closed")

	// ErrSchedule is the error wrapped, along with the error of the
	// [flam.ICronTriggerFactory], by the error returned from the provider
	// of the scheduler process when the schedule of a job is invalid, or
	// names a time zone that cannot be loaded, and from the Run method of
	// the scheduler process when the trigger of a job cannot be created.
	ErrSchedule = errors.New("unable to schedule job")

	// ErrJob is the error wrapped, along with the error the job returned,
	// by the failure of a job signalled to the logger.
	ErrJob = errors.New("scheduled job failed")

	// ErrPanic is the error wrapped, along with the value it panicked with
	// when an error, by the failure of a job signalled to the logger when
	// it panicked.
	ErrPanic = errors.New("scheduled job panicked")

	// ErrExit is the error wrapped by the failure of a job signalled to
	// the logger when it ended its goroutine with [runtime.Goexit].
	ErrExit = errors.New("scheduled job exited")

	// ErrTimeout is the error wrapped by the cause of the cancellation of
	// the context of a run of a job, as returned by [context.Cause], once
	// its timeout elapsed, and by the failure of the job signalled to the
	// logger then, along with the error the job returned, if any.
	ErrTimeout = errors.New("scheduled job timed out")

	// ErrLock is the error wrapped, along with the error of the
	// [flam.ILocker] or of the [flam.ILock], by the failure of a singleton
	// job signalled to the logger when its lock cannot be acquired or
	// released.
	ErrLock = errors.New("unable to lock scheduled job")

	// ErrUnknownJob is the error wrapped by the error returned from the
	// control methods of the scheduler when no job has the id given.
	ErrUnknownJob = errors.New("unknown scheduled job")

	// ErrObserve is the error wrapped, along with the error of the
	// configuration, by the error returned from the Run method of the
	// scheduler when it cannot observe the configuration of the jobs, as
	// when another observer uses one of its observer ids.
	ErrObserve = errors.New("unable to observe scheduled job configuration")

	// ErrLockLost is the error wrapped by the cause of the cancellation of
	// the context of a run of a singleton job, as returned by
	// [context.Cause], once its lock is lost, as another instance may then
	// run the job, and by the failure of the job signalled to the logger
	// then, along with the error the job returned, if any.
	ErrLockLost = errors.New("scheduled job lock lost")
)

// newErrInvalidJob returns the error wrapping ErrInvalidJob with the message
// and the ErrorFieldID context field.
func newErrInvalidJob(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidJob, message).
		With(ErrorFieldID, id)
}

// newErrDuplicateJob returns the error wrapping ErrDuplicateJob with the
// message and the ErrorFieldID context field.
func newErrDuplicateJob(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrDuplicateJob, message).
		With(ErrorFieldID, id)
}

// newErrLocker returns the error wrapping ErrLocker, joined with the cause
// when not nil, with the message and the ErrorFieldID and ErrorFieldLocker
// context fields.
func newErrLocker(
	message string,
	id string,
	locker string,
	cause error,
) *flam.Error {
	err := ErrLocker
	if cause != nil {
		err = fmt.Errorf("%w: %w", ErrLocker, cause)
	}
	return flam.NewWrappedError(err, message).
		With(ErrorFieldID, id).
		With(ErrorFieldLocker, locker)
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

// newErrUnknownJob returns the error wrapping ErrUnknownJob with the
// message and the ErrorFieldID context field.
func newErrUnknownJob(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrUnknownJob, message).
		With(ErrorFieldID, id)
}

// newErrObserve returns the error wrapping ErrObserve, joined with the
// cause, with the message and the ErrorFieldID context field, holding
// ProcessId.
func newErrObserve(
	message string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrObserve, cause), message).
		With(ErrorFieldID, ProcessId)
}

// newErrSchedule returns the error wrapping ErrSchedule, joined with the
// cause, with the message and the ErrorFieldID context field.
func newErrSchedule(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrSchedule, cause), message).
		With(ErrorFieldID, id)
}

// newErrJob returns the error wrapping ErrJob, joined with the cause, with
// the message and the ErrorFieldID context field.
func newErrJob(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrJob, cause), message).
		With(ErrorFieldID, id)
}

// newErrExit returns the error wrapping ErrExit with the message and the
// ErrorFieldID context field.
func newErrExit(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrExit, message).
		With(ErrorFieldID, id)
}

// newErrLock returns the error wrapping ErrLock, joined with the cause, with
// the message and the ErrorFieldID context field.
func newErrLock(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrLock, cause), message).
		With(ErrorFieldID, id)
}

// newErrLockLost returns the error wrapping ErrLockLost, joined with the
// error the job returned when not nil, with the message and the
// ErrorFieldID context field.
func newErrLockLost(
	message string,
	id string,
	err error,
) *flam.Error {
	sentinel := ErrLockLost
	if err != nil {
		sentinel = fmt.Errorf("%w: %w", ErrLockLost, err)
	}
	return flam.NewWrappedError(sentinel, message).
		With(ErrorFieldID, id)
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

// newErrPanic returns the error wrapping ErrPanic, joined with the value
// the job of the id panicked with when an error, with the message and the
// ErrorFieldID, ErrorFieldPanic and ErrorFieldStack context fields.
func newErrPanic(
	message string,
	id string,
	value any,
	stack []byte,
) *flam.Error {
	sentinel := ErrPanic
	if err, ok := value.(error); ok {
		sentinel = fmt.Errorf("%w: %w", ErrPanic, err)
	}
	return flam.NewWrappedError(sentinel, message).
		With(ErrorFieldID, id).
		With(ErrorFieldPanic, value).
		With(ErrorFieldStack, string(stack))
}

// newErrTimeout returns the error wrapping ErrTimeout, joined with the
// error the job returned when not nil, with the message and the
// ErrorFieldID and ErrorFieldTimeout context fields.
func newErrTimeout(
	message string,
	id string,
	timeout time.Duration,
	err error,
) *flam.Error {
	sentinel := ErrTimeout
	if err != nil {
		sentinel = fmt.Errorf("%w: %w", ErrTimeout, err)
	}
	return flam.NewWrappedError(sentinel, message).
		With(ErrorFieldID, id).
		With(ErrorFieldTimeout, timeout)
}
