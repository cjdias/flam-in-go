package database

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the check configuration, or its default,
	// does not hold a value of the expected type: a kind read by
	// [github.com/cjdias/flam-in-go/pkg/flam/health.ParseKind] and a
	// non-empty connection id.
	ErrInvalidField = errors.New("invalid database health check field")

	// ErrNoFactory is the error wrapped by the error returned from the
	// creator when the container provides no
	// [flam.IDatabaseConnectionFactory], as the bundle of
	// [github.com/cjdias/flam-in-go/pkg/flam/database] is not registered.
	ErrNoFactory = errors.New("no database connection factory")

	// ErrUnknownConnection is the error wrapped by the error returned from
	// the creator when the connection factory has no connection of the id.
	ErrUnknownConnection = errors.New("unknown database connection")

	// ErrConnection is the error wrapped, along with the error of the
	// connection factory, or of the connection, by the error of a check
	// when the connection, or its pool, cannot be taken.
	ErrConnection = errors.New("unable to get database connection")

	// ErrPing is the error wrapped, along with the error of the ping, by
	// the error of a check when the database does not answer.
	ErrPing = errors.New("unable to ping database")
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

// newErrNoFactory returns the error wrapping ErrNoFactory with the message
// and the ErrorFieldID context field.
func newErrNoFactory(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrNoFactory, message).
		With(ErrorFieldID, id)
}

// newErrUnknownConnection returns the error wrapping ErrUnknownConnection
// with the message and the ErrorFieldID and ErrorFieldConnection context
// fields.
func newErrUnknownConnection(
	message string,
	id string,
	connection string,
) *flam.Error {
	return flam.NewWrappedError(ErrUnknownConnection, message).
		With(ErrorFieldID, id).
		With(ErrorFieldConnection, connection)
}

// newErrConnection returns the error wrapping ErrConnection, joined with
// the cause, with the message and the ErrorFieldID and
// ErrorFieldConnection context fields.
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

// newErrPing returns the error wrapping ErrPing, joined with the cause,
// with the message and the ErrorFieldID and ErrorFieldConnection context
// fields.
func newErrPing(
	message string,
	id string,
	connection string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrPing, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldConnection, connection)
}
