package database

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the store configuration, or its default,
	// does not hold a value of the expected type and range: a non-empty
	// connection id, a migrate bool and a cleanup interval of more than 0.
	ErrInvalidField = errors.New("invalid database rate limit store field")

	// ErrConnection is the error wrapped, along with the error of the
	// [github.com/cjdias/flam-in-go/pkg/flam.IDatabaseConnectionFactory],
	// by the error returned from the creator when the database connection
	// cannot be taken from the factory, or when the container provides no
	// factory, as the database bundle is not registered.
	ErrConnection = errors.New("unable to get database rate limit store connection")

	// ErrClock is the error wrapped by the error returned from the creator
	// when no bundle provides the
	// [github.com/cjdias/flam-in-go/pkg/flam.IClock].
	ErrClock = errors.New("unable to get database rate limit store clock")

	// ErrMigrate is the error wrapped, along with the error of gorm, by
	// the error returned from the creator, or from [Migrate], when the
	// [Table] table cannot be created or updated.
	ErrMigrate = errors.New("unable to migrate rate limit table")
)

// Causes of the errors of the creator and the backend.
var (
	// errNoFactory is the cause of the ErrConnection errors when the
	// container provides no connection factory.
	errNoFactory = errors.New("no database connection factory, register the database bundle")

	// errContention is the cause of the ratelimit.ErrStorage errors when
	// the row of a bucket kept changing between the statements of a take.
	errContention = errors.New("rate limit bucket changed by concurrent takes")
)

// newErrInvalidField returns the error wrapping ErrInvalidField with the
// message and the ratelimit.ErrorFieldID and ErrorFieldField context
// fields.
func newErrInvalidField(
	message string,
	id string,
	field string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidField, message).
		With(ratelimit.ErrorFieldID, id).
		With(ErrorFieldField, field)
}

// newErrClock returns the error wrapping ErrClock with the message and the
// ratelimit.ErrorFieldID context field.
func newErrClock(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrClock, message).
		With(ratelimit.ErrorFieldID, id)
}

// newErrConnection returns the error wrapping ErrConnection, joined with
// the cause, with the message and the ratelimit.ErrorFieldID and
// ErrorFieldConnection context fields.
func newErrConnection(
	message string,
	id string,
	connection string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrConnection, cause), message).
		With(ratelimit.ErrorFieldID, id).
		With(ErrorFieldConnection, connection)
}

// newErrMigrate returns the error wrapping ErrMigrate, joined with the
// cause, with the message.
func newErrMigrate(
	message string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrMigrate, cause), message)
}

// newErrMigrateStore returns the error wrapping ErrMigrate, joined with the
// cause, with the message and the ratelimit.ErrorFieldID and
// ErrorFieldConnection context fields.
func newErrMigrateStore(
	message string,
	id string,
	connection string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrMigrate, cause), message).
		With(ratelimit.ErrorFieldID, id).
		With(ErrorFieldConnection, connection)
}
