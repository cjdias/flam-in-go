package database

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidConnections is the error wrapped by the error of the
	// container when the value at [ConnectionsConfigPath] is not a list of
	// connection ids.
	ErrInvalidConnections = errors.New("invalid metrics database connections")

	// ErrMissingFactory is the error wrapped by the error of the
	// container when connections are listed at [ConnectionsConfigPath]
	// while the container provides no [flam.IDatabaseConnectionFactory].
	ErrMissingFactory = errors.New("database connection factory not provided by the container")

	// ErrConnection is the error wrapped, along with the error of the
	// factory or of the connection, by the error of the container when a
	// connection, or its pool, cannot be taken.
	ErrConnection = errors.New("unable to get metrics database connection")
)

// newErrInvalidConnections returns the error wrapping
// ErrInvalidConnections with the message and the ErrorFieldPath context
// field.
func newErrInvalidConnections(
	message string,
	path string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidConnections, message).
		With(ErrorFieldPath, path)
}

// newErrMissingFactory returns the error wrapping ErrMissingFactory with
// the message.
func newErrMissingFactory(
	message string,
) *flam.Error {
	return flam.NewWrappedError(ErrMissingFactory, message)
}

// newErrConnection returns the error wrapping ErrConnection, joined with
// the cause, with the message and the ErrorFieldID context field.
func newErrConnection(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrConnection, cause), message).
		With(ErrorFieldID, id)
}
