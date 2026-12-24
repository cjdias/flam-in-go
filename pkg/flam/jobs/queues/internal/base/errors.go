package base

import (
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs"
)

// NewErrUnsupportedOption returns the error wrapping
// jobs.ErrUnsupportedOption with the message and the jobs.ErrorFieldID and
// jobs.ErrorFieldKind context fields.
func NewErrUnsupportedOption(
	message string,
	id string,
	kind string,
) *flam.Error {
	return flam.NewWrappedError(jobs.ErrUnsupportedOption, message).
		With(jobs.ErrorFieldID, id).
		With(jobs.ErrorFieldKind, kind)
}

// NewErrEnqueue returns the error wrapping jobs.ErrEnqueue, joined with
// the cause, with the message and the jobs.ErrorFieldID and
// jobs.ErrorFieldKind context fields.
func NewErrEnqueue(
	message string,
	id string,
	kind string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", jobs.ErrEnqueue, cause), message).
		With(jobs.ErrorFieldID, id).
		With(jobs.ErrorFieldKind, kind)
}

// NewErrRunning returns the error wrapping jobs.ErrRunning with the
// message and the jobs.ErrorFieldID context field.
func NewErrRunning(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(jobs.ErrRunning, message).
		With(jobs.ErrorFieldID, id)
}

// WithJob returns the error with the jobs.ErrorFieldID,
// jobs.ErrorFieldJob, jobs.ErrorFieldKind and jobs.ErrorFieldAttempt
// context fields of the job, for the drivers to add to the errors of their
// jobs.
func WithJob(
	err *flam.Error,
	j flam.IJob,
) *flam.Error {
	return err.
		With(jobs.ErrorFieldID, j.Queue()).
		With(jobs.ErrorFieldJob, j.Id()).
		With(jobs.ErrorFieldKind, j.Kind()).
		With(jobs.ErrorFieldAttempt, j.Attempt())
}

// newErrNilHandler returns the error wrapping jobs.ErrNilHandler with the
// message and the jobs.ErrorFieldID context field.
func newErrNilHandler(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(jobs.ErrNilHandler, message).
		With(jobs.ErrorFieldID, id)
}

// newErrDuplicateKind returns the error wrapping jobs.ErrDuplicateKind
// with the message and the jobs.ErrorFieldID and jobs.ErrorFieldKind
// context fields.
func newErrDuplicateKind(
	message string,
	id string,
	kind string,
) *flam.Error {
	return flam.NewWrappedError(jobs.ErrDuplicateKind, message).
		With(jobs.ErrorFieldID, id).
		With(jobs.ErrorFieldKind, kind)
}

// newErrClosed returns the error wrapping jobs.ErrClosed with the message
// and the jobs.ErrorFieldID and jobs.ErrorFieldKind context fields.
func newErrClosed(
	message string,
	id string,
	kind string,
) *flam.Error {
	return flam.NewWrappedError(jobs.ErrClosed, message).
		With(jobs.ErrorFieldID, id).
		With(jobs.ErrorFieldKind, kind)
}

// newErrInvalidKind returns the error wrapping jobs.ErrInvalidKind with
// the message and the jobs.ErrorFieldID and jobs.ErrorFieldKind context
// fields.
func newErrInvalidKind(
	message string,
	id string,
	kind string,
) *flam.Error {
	return flam.NewWrappedError(jobs.ErrInvalidKind, message).
		With(jobs.ErrorFieldID, id).
		With(jobs.ErrorFieldKind, kind)
}

// newErrInvalidOption returns the error wrapping jobs.ErrInvalidOption
// with the message and the jobs.ErrorFieldID and jobs.ErrorFieldKind
// context fields.
func newErrInvalidOption(
	message string,
	id string,
	kind string,
) *flam.Error {
	return flam.NewWrappedError(jobs.ErrInvalidOption, message).
		With(jobs.ErrorFieldID, id).
		With(jobs.ErrorFieldKind, kind)
}

// newErrEncode returns the error wrapping jobs.ErrEncode, joined with the
// cause, with the message and the jobs.ErrorFieldID and
// jobs.ErrorFieldKind context fields.
func newErrEncode(
	message string,
	id string,
	kind string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", jobs.ErrEncode, cause), message).
		With(jobs.ErrorFieldID, id).
		With(jobs.ErrorFieldKind, kind)
}

// newErrUnknownKind returns the error wrapping jobs.ErrUnknownKind with
// the message and the context fields of the job.
func newErrUnknownKind(
	message string,
	j flam.IJob,
) *flam.Error {
	return WithJob(flam.NewWrappedError(jobs.ErrUnknownKind, message), j)
}

// newErrHandler returns the error wrapping jobs.ErrHandler, joined with
// the cause, with the message and the context fields of the job.
func newErrHandler(
	message string,
	j flam.IJob,
	cause error,
) *flam.Error {
	return WithJob(flam.NewWrappedError(fmt.Errorf("%w: %w", jobs.ErrHandler, cause), message), j)
}

// newErrHandlerPanic returns the error wrapping jobs.ErrHandlerPanic,
// joined with the cause when not nil, with the message, the context fields
// of the job and the jobs.ErrorFieldPanic and jobs.ErrorFieldStack context
// fields.
func newErrHandlerPanic(
	message string,
	j flam.IJob,
	value any,
	stack string,
	cause error,
) *flam.Error {
	err := jobs.ErrHandlerPanic
	if cause != nil {
		err = fmt.Errorf("%w: %w", jobs.ErrHandlerPanic, cause)
	}
	return WithJob(flam.NewWrappedError(err, message), j).
		With(jobs.ErrorFieldPanic, value).
		With(jobs.ErrorFieldStack, stack)
}

// newErrDead returns the error wrapping jobs.ErrDead, joined with the
// cause, with the message and the context fields of the job.
func newErrDead(
	message string,
	j flam.IJob,
	cause error,
) *flam.Error {
	return WithJob(flam.NewWrappedError(fmt.Errorf("%w: %w", jobs.ErrDead, cause), message), j)
}
