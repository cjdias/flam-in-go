package mongo

import (
	"errors"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrNilClient is the error wrapped by the error returned from
	// [NewConnection] when the client is nil.
	ErrNilClient = errors.New("nil mongo client")

	// ErrEmptyDatabase is the error wrapped by the error returned from
	// [NewConnection] when the name of the default database is empty.
	ErrEmptyDatabase = errors.New("empty mongo database name")
)

// newErrNilClient returns the error wrapping ErrNilClient with the message
// and the ErrorFieldID context field.
func newErrNilClient(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilClient, message).
		With(ErrorFieldID, id)
}

// newErrEmptyDatabase returns the error wrapping ErrEmptyDatabase with the
// message and the ErrorFieldID context field.
func newErrEmptyDatabase(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrEmptyDatabase, message).
		With(ErrorFieldID, id)
}

// newErrConnection returns the error wrapping the error of the client with
// the message and the ErrorFieldID context field.
func newErrConnection(
	message string,
	id string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(err, message).
		With(ErrorFieldID, id)
}
