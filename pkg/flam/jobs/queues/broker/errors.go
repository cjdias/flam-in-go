package broker

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs/queues/internal/base"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the queue configuration, or its default,
	// does not hold a value of the expected type and range.
	ErrInvalidField = errors.New("invalid broker job queue field")

	// ErrBroker is the error wrapped, along with the error of the
	// [flam.IBrokerFactory], by the error returned from the creator when
	// the broker cannot be taken from the factory, or when the container
	// provides no factory.
	ErrBroker = errors.New("unable to get job queue broker")

	// ErrBroadcast is the error wrapped by the error returned from the
	// creator when the broker broadcasts, or cannot tell whether it does,
	// as each worker of every process would then run every job.
	ErrBroadcast = errors.New("job queue broker broadcasts")

	// ErrDecode is the error wrapped, along with the error of the decoder
	// when there is one, by the error a worker logs when a message of its
	// topic is no job, dropping it.
	ErrDecode = errors.New("unable to decode job message")

	// ErrPublish is the error wrapped, along with the error of the broker,
	// by the error a worker logs when it cannot publish the retry or the
	// dead job of a failed attempt, leaving the message of the attempt
	// unacknowledged for the broker to deliver it again.
	ErrPublish = errors.New("unable to publish job")
)

// Causes of the errors of the creator and the worker.
var (
	// errNoFactory is the cause of the ErrBroker errors when the container
	// provides no broker factory.
	errNoFactory = errors.New("no broker factory, register the broker bundle")

	// errNoJob is the cause of the ErrDecode error of a JSON message that
	// is no job envelope.
	errNoJob = errors.New("no job envelope")

	// errStopping is the error leaving unacknowledged the message received
	// once the worker is stopping.
	errStopping = errors.New("job worker stopping")
)

// newErrInvalidField returns the error wrapping ErrInvalidField with the
// message and the jobs.ErrorFieldID and ErrorFieldField context fields.
func newErrInvalidField(
	message string,
	id string,
	field string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidField, message).
		With(jobs.ErrorFieldID, id).
		With(ErrorFieldField, field)
}

// newErrBroker returns the error wrapping ErrBroker, joined with the
// cause, with the message and the jobs.ErrorFieldID and ErrorFieldBroker
// context fields.
func newErrBroker(
	message string,
	id string,
	broker string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrBroker, cause), message).
		With(jobs.ErrorFieldID, id).
		With(ErrorFieldBroker, broker)
}

// newErrBroadcast returns the error wrapping ErrBroadcast with the message
// and the jobs.ErrorFieldID and ErrorFieldBroker context fields.
func newErrBroadcast(
	message string,
	id string,
	broker string,
) *flam.Error {
	return flam.NewWrappedError(ErrBroadcast, message).
		With(jobs.ErrorFieldID, id).
		With(ErrorFieldBroker, broker)
}

// newErrDecode returns the error wrapping ErrDecode, joined with the
// cause, with the message and the jobs.ErrorFieldID and ErrorFieldMessage
// context fields.
func newErrDecode(
	message string,
	id string,
	msg string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrDecode, cause), message).
		With(jobs.ErrorFieldID, id).
		With(ErrorFieldMessage, msg)
}

// newErrPublish returns the error wrapping ErrPublish, joined with the
// cause, with the message and the context fields of the job.
func newErrPublish(
	message string,
	j flam.IJob,
	cause error,
) *flam.Error {
	return base.WithJob(flam.NewWrappedError(fmt.Errorf("%w: %w", ErrPublish, cause), message), j)
}
