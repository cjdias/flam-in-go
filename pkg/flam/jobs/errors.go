package jobs

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// queue creator when a field of the queue configuration, or its
	// default, does not hold a value of the expected type and range.
	ErrInvalidField = errors.New("invalid job queue field")

	// ErrConnection is the error wrapped, along with the error of the
	// [flam.IDatabaseConnectionFactory], by the error returned from the
	// queue creator when the database connection cannot be taken from the
	// factory, or when the container provides no factory.
	ErrConnection = errors.New("unable to get job queue connection")

	// ErrBroker is the error wrapped, along with the error of the
	// [flam.IBrokerFactory], by the error returned from the queue creator
	// when the wakeup broker cannot be taken from the factory, or when the
	// container provides no factory.
	ErrBroker = errors.New("unable to get job queue broker")

	// ErrMigrate is the error wrapped, along with the error of gorm, by
	// the error returned from the queue creator, or from [Migrate], when
	// the [Table] table cannot be created or updated.
	ErrMigrate = errors.New("unable to migrate job table")

	// ErrNilHandler is the error wrapped by the error returned from the
	// queue creator when a handler of the [HandlerGroup] group is nil.
	ErrNilHandler = errors.New("nil job handler")

	// ErrDuplicateKind is the error wrapped by the error returned from the
	// queue creator when two handlers of the [HandlerGroup] group handle
	// the same kind.
	ErrDuplicateKind = errors.New("duplicate job handler kind")

	// ErrClosed is the error wrapped by the error returned from the
	// Enqueue method of a closed queue.
	ErrClosed = errors.New("job queue closed")

	// ErrInvalidKind is the error wrapped by the error returned from the
	// Enqueue method of a queue when the kind is empty.
	ErrInvalidKind = errors.New("invalid job kind")

	// ErrInvalidOption is the error wrapped by the error returned from the
	// Enqueue method of a queue when the maximum number of attempts is
	// negative.
	ErrInvalidOption = errors.New("invalid job option")

	// ErrEncode is the error wrapped, along with the error of the encoder,
	// by the error returned from the Enqueue method of a queue when the
	// payload cannot be encoded.
	ErrEncode = errors.New("unable to encode job payload")

	// ErrEnqueue is the error wrapped, along with the error of gorm, by
	// the error returned from the Enqueue method of a queue when the job
	// cannot be stored.
	ErrEnqueue = errors.New("unable to enqueue job")

	// ErrRunning is the error wrapped by the error returned from the Run
	// method of the worker of a queue when it runs already.
	ErrRunning = errors.New("job worker running")

	// ErrClaim is the error wrapped, along with the error of gorm, by the
	// error a worker logs when it cannot claim a job, polling again later.
	ErrClaim = errors.New("unable to claim job")

	// ErrRecord is the error wrapped, along with the error of gorm, by the
	// error a worker logs when it cannot record the outcome of a job,
	// which runs again once its lease expires.
	ErrRecord = errors.New("unable to record job outcome")

	// ErrLeaseLost is the error wrapped by the error a worker logs when
	// the job it ran was claimed by another worker, as its lease expired,
	// its outcome being dropped, found by the renewal of its lease, the
	// context of its handler being then done, or when recording its
	// outcome.
	ErrLeaseLost = errors.New("job lease lost")

	// ErrHeartbeat is the error wrapped, along with the error of gorm, by
	// the error a worker logs when it cannot renew the lease of a job
	// running, trying again at the next renewal.
	ErrHeartbeat = errors.New("unable to renew job lease")

	// ErrUnknownKind is the error wrapped by the error failing the attempt
	// of a job of a kind no handler handles.
	ErrUnknownKind = errors.New("unknown job kind")

	// ErrHandler is the error wrapped, along with the error of the
	// handler, by the error failing the attempt of a job whose handler
	// returned an error.
	ErrHandler = errors.New("job handler failed")

	// ErrHandlerPanic is the error wrapped, joined with the panic value
	// when it is an error, by the error failing the attempt of a job whose
	// handler panicked.
	ErrHandlerPanic = errors.New("job handler panicked")

	// ErrLeaseExpired is the error wrapped by the error making dead a job
	// claimed again, as its lease expired, once out of attempts.
	ErrLeaseExpired = errors.New("job lease expired")

	// ErrDead is the error wrapped by the error a worker logs when a job
	// runs out of attempts.
	ErrDead = errors.New("job dead")

	// ErrCleanup is the error wrapped, along with the error of gorm, by
	// the error a worker logs when it cannot delete the completed jobs
	// past their retention.
	ErrCleanup = errors.New("unable to clean up jobs")

	// ErrWakeup is the error wrapped, along with the error of the broker,
	// by the error logged when a wakeup notification cannot be published
	// or subscribed to, the worker then relying on its polls.
	ErrWakeup = errors.New("unable to use job wakeup notifications")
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

// newErrConnection returns the error wrapping ErrConnection, joined with the
// cause, with the message and the ErrorFieldID and ErrorFieldConnection
// context fields.
func newErrConnection(
	message string,
	id string,
	connection string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrConnection, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldConnection, connection)
}

// newErrBroker returns the error wrapping ErrBroker, joined with the cause,
// with the message and the ErrorFieldID and ErrorFieldBroker context fields.
func newErrBroker(
	message string,
	id string,
	broker string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrBroker, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldBroker, broker)
}

// newErrMigrate returns the error wrapping ErrMigrate, joined with the
// cause, with the message.
func newErrMigrate(
	message string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrMigrate, cause), message)
}

// newErrMigrateQueue returns the error wrapping ErrMigrate, joined with the
// cause, with the message and the ErrorFieldID and ErrorFieldConnection
// context fields.
func newErrMigrateQueue(
	message string,
	id string,
	connection string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrMigrate, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldConnection, connection)
}

// newErrNilHandler returns the error wrapping ErrNilHandler with the message
// and the ErrorFieldID context field.
func newErrNilHandler(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilHandler, message).
		With(ErrorFieldID, id)
}

// newErrDuplicateKind returns the error wrapping ErrDuplicateKind with the
// message and the ErrorFieldID and ErrorFieldKind context fields.
func newErrDuplicateKind(
	message string,
	id string,
	kind string,
) *flam.Error {
	return flam.NewWrappedError(ErrDuplicateKind, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKind, kind)
}

// newErrClosed returns the error wrapping ErrClosed with the message and the
// ErrorFieldID and ErrorFieldKind context fields.
func newErrClosed(
	message string,
	id string,
	kind string,
) *flam.Error {
	return flam.NewWrappedError(ErrClosed, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKind, kind)
}

// newErrInvalidKind returns the error wrapping ErrInvalidKind with the
// message and the ErrorFieldID and ErrorFieldKind context fields.
func newErrInvalidKind(
	message string,
	id string,
	kind string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidKind, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKind, kind)
}

// newErrInvalidOption returns the error wrapping ErrInvalidOption with the
// message and the ErrorFieldID and ErrorFieldKind context fields.
func newErrInvalidOption(
	message string,
	id string,
	kind string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidOption, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKind, kind)
}

// newErrEncode returns the error wrapping ErrEncode, joined with the cause,
// with the message and the ErrorFieldID and ErrorFieldKind context fields.
func newErrEncode(
	message string,
	id string,
	kind string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrEncode, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldKind, kind)
}

// newErrEnqueue returns the error wrapping ErrEnqueue, joined with the
// cause, with the message and the ErrorFieldID and ErrorFieldKind context
// fields.
func newErrEnqueue(
	message string,
	id string,
	kind string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrEnqueue, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldKind, kind)
}

// newErrWakeup returns the error wrapping ErrWakeup, joined with the cause,
// with the message and the ErrorFieldID and ErrorFieldBroker context fields.
func newErrWakeup(
	message string,
	id string,
	broker string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrWakeup, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldBroker, broker)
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

// newErrClaim returns the error wrapping ErrClaim, joined with the cause,
// with the message and the ErrorFieldID context field.
func newErrClaim(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrClaim, cause), message).
		With(ErrorFieldID, id)
}

// newErrCleanup returns the error wrapping ErrCleanup, joined with the
// cause, with the message and the ErrorFieldID context field.
func newErrCleanup(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrCleanup, cause), message).
		With(ErrorFieldID, id)
}

// newErrLeaseExpired returns the error wrapping ErrLeaseExpired with the
// message and the ErrorFieldID, ErrorFieldJob, ErrorFieldKind and
// ErrorFieldAttempt context fields of the job.
func newErrLeaseExpired(
	message string,
	j *job,
) *flam.Error {
	return flam.NewWrappedError(ErrLeaseExpired, message).
		With(ErrorFieldID, j.row.Queue).
		With(ErrorFieldJob, j.Id()).
		With(ErrorFieldKind, j.row.Kind).
		With(ErrorFieldAttempt, j.row.Attempt)
}

// newErrUnknownKind returns the error wrapping ErrUnknownKind with the
// message and the ErrorFieldID, ErrorFieldJob, ErrorFieldKind and
// ErrorFieldAttempt context fields of the job.
func newErrUnknownKind(
	message string,
	j *job,
) *flam.Error {
	return flam.NewWrappedError(ErrUnknownKind, message).
		With(ErrorFieldID, j.row.Queue).
		With(ErrorFieldJob, j.Id()).
		With(ErrorFieldKind, j.row.Kind).
		With(ErrorFieldAttempt, j.row.Attempt)
}

// newErrHandler returns the error wrapping ErrHandler, joined with the
// cause, with the message and the ErrorFieldID, ErrorFieldJob,
// ErrorFieldKind and ErrorFieldAttempt context fields of the job.
func newErrHandler(
	message string,
	j *job,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrHandler, cause), message).
		With(ErrorFieldID, j.row.Queue).
		With(ErrorFieldJob, j.Id()).
		With(ErrorFieldKind, j.row.Kind).
		With(ErrorFieldAttempt, j.row.Attempt)
}

// newErrHandlerPanic returns the error wrapping ErrHandlerPanic, joined with
// the cause when not nil, with the message, the ErrorFieldID, ErrorFieldJob,
// ErrorFieldKind and ErrorFieldAttempt context fields of the job and the
// ErrorFieldPanic and ErrorFieldStack context fields.
func newErrHandlerPanic(
	message string,
	j *job,
	value any,
	stack string,
	cause error,
) *flam.Error {
	err := ErrHandlerPanic
	if cause != nil {
		err = fmt.Errorf("%w: %w", ErrHandlerPanic, cause)
	}
	return flam.NewWrappedError(err, message).
		With(ErrorFieldID, j.row.Queue).
		With(ErrorFieldJob, j.Id()).
		With(ErrorFieldKind, j.row.Kind).
		With(ErrorFieldAttempt, j.row.Attempt).
		With(ErrorFieldPanic, value).
		With(ErrorFieldStack, stack)
}

// newErrDead returns the error wrapping ErrDead, joined with the cause, with
// the message and the ErrorFieldID, ErrorFieldJob, ErrorFieldKind and
// ErrorFieldAttempt context fields of the job.
func newErrDead(
	message string,
	j *job,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrDead, cause), message).
		With(ErrorFieldID, j.row.Queue).
		With(ErrorFieldJob, j.Id()).
		With(ErrorFieldKind, j.row.Kind).
		With(ErrorFieldAttempt, j.row.Attempt)
}

// newErrRecord returns the error wrapping ErrRecord, joined with the cause,
// with the message and the ErrorFieldID, ErrorFieldJob, ErrorFieldKind and
// ErrorFieldAttempt context fields of the job.
func newErrRecord(
	message string,
	j *job,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRecord, cause), message).
		With(ErrorFieldID, j.row.Queue).
		With(ErrorFieldJob, j.Id()).
		With(ErrorFieldKind, j.row.Kind).
		With(ErrorFieldAttempt, j.row.Attempt)
}

// newErrLeaseLost returns the error wrapping ErrLeaseLost with the message
// and the ErrorFieldID, ErrorFieldJob, ErrorFieldKind and ErrorFieldAttempt
// context fields of the job.
func newErrLeaseLost(
	message string,
	j *job,
) *flam.Error {
	return flam.NewWrappedError(ErrLeaseLost, message).
		With(ErrorFieldID, j.row.Queue).
		With(ErrorFieldJob, j.Id()).
		With(ErrorFieldKind, j.row.Kind).
		With(ErrorFieldAttempt, j.row.Attempt)
}

// newErrHeartbeat returns the error wrapping ErrHeartbeat, joined with the
// cause, with the message and the ErrorFieldID, ErrorFieldJob,
// ErrorFieldKind and ErrorFieldAttempt context fields of the job.
func newErrHeartbeat(
	message string,
	j *job,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrHeartbeat, cause), message).
		With(ErrorFieldID, j.row.Queue).
		With(ErrorFieldJob, j.Id()).
		With(ErrorFieldKind, j.row.Kind).
		With(ErrorFieldAttempt, j.row.Attempt)
}
