package database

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
	ErrInvalidField = errors.New("invalid database job queue field")

	// ErrConnection is the error wrapped, along with the error of the
	// [flam.IDatabaseConnectionFactory], by the error returned from the
	// creator when the database connection cannot be taken from the
	// factory, or when the container provides no factory.
	ErrConnection = errors.New("unable to get job queue connection")

	// ErrBroker is the error wrapped, along with the error of the
	// [flam.IBrokerFactory], by the error returned from the creator when
	// the wakeup broker cannot be taken from the factory, or when the
	// container provides no factory.
	ErrBroker = errors.New("unable to get job queue wakeup broker")

	// ErrMigrate is the error wrapped, along with the error of gorm, by
	// the error returned from the creator, or from [Migrate], when the
	// [Table] table cannot be created or updated.
	ErrMigrate = errors.New("unable to migrate job table")

	// ErrClaim is the error wrapped, along with the error of gorm, by the
	// error a worker logs when it cannot claim jobs, polling again later.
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

	// ErrLeaseExpired is the error wrapped by the error making dead a job
	// claimed again, as its lease expired, once out of attempts.
	ErrLeaseExpired = errors.New("job lease expired")

	// ErrCleanup is the error wrapped, along with the error of gorm, by
	// the error a worker logs when it cannot delete the completed jobs
	// past their retention.
	ErrCleanup = errors.New("unable to clean up jobs")

	// ErrWakeup is the error wrapped, along with the error of the broker,
	// by the error logged when a wakeup notification cannot be published
	// or subscribed to, the worker then relying on its polls.
	ErrWakeup = errors.New("unable to use job wakeup notifications")
)

// Causes of the ErrConnection and ErrBroker errors when the container
// provides no factory.
var (
	errNoConnectionFactory = errors.New("no database connection factory, register the database bundle")
	errNoBrokerFactory     = errors.New("no broker factory, register the broker bundle")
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

// newErrConnection returns the error wrapping ErrConnection, joined with
// the cause, with the message and the jobs.ErrorFieldID and
// ErrorFieldConnection context fields.
func newErrConnection(
	message string,
	id string,
	connection string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrConnection, cause), message).
		With(jobs.ErrorFieldID, id).
		With(ErrorFieldConnection, connection)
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

// newErrMigrate returns the error wrapping ErrMigrate, joined with the
// cause, with the message.
func newErrMigrate(
	message string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrMigrate, cause), message)
}

// newErrMigrateQueue returns the error wrapping ErrMigrate, joined with
// the cause, with the message and the jobs.ErrorFieldID and
// ErrorFieldConnection context fields.
func newErrMigrateQueue(
	message string,
	id string,
	connection string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrMigrate, cause), message).
		With(jobs.ErrorFieldID, id).
		With(ErrorFieldConnection, connection)
}

// newErrWakeup returns the error wrapping ErrWakeup, joined with the
// cause, with the message and the jobs.ErrorFieldID and ErrorFieldBroker
// context fields.
func newErrWakeup(
	message string,
	id string,
	broker string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrWakeup, cause), message).
		With(jobs.ErrorFieldID, id).
		With(ErrorFieldBroker, broker)
}

// newErrClaim returns the error wrapping ErrClaim, joined with the cause,
// with the message and the jobs.ErrorFieldID context field.
func newErrClaim(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrClaim, cause), message).
		With(jobs.ErrorFieldID, id)
}

// newErrCleanup returns the error wrapping ErrCleanup, joined with the
// cause, with the message and the jobs.ErrorFieldID context field.
func newErrCleanup(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrCleanup, cause), message).
		With(jobs.ErrorFieldID, id)
}

// newErrLeaseExpired returns the error wrapping ErrLeaseExpired with the
// message and the context fields of the job.
func newErrLeaseExpired(
	message string,
	j flam.IJob,
) *flam.Error {
	return base.WithJob(flam.NewWrappedError(ErrLeaseExpired, message), j)
}

// newErrRecord returns the error wrapping ErrRecord, joined with the
// cause, with the message and the context fields of the job.
func newErrRecord(
	message string,
	j flam.IJob,
	cause error,
) *flam.Error {
	return base.WithJob(flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRecord, cause), message), j)
}

// newErrLeaseLost returns the error wrapping ErrLeaseLost with the message
// and the context fields of the job.
func newErrLeaseLost(
	message string,
	j flam.IJob,
) *flam.Error {
	return base.WithJob(flam.NewWrappedError(ErrLeaseLost, message), j)
}

// newErrHeartbeat returns the error wrapping ErrHeartbeat, joined with the
// cause, with the message and the context fields of the job.
func newErrHeartbeat(
	message string,
	j flam.IJob,
	cause error,
) *flam.Error {
	return base.WithJob(flam.NewWrappedError(fmt.Errorf("%w: %w", ErrHeartbeat, cause), message), j)
}
