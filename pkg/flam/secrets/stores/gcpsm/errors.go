package gcpsm

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the store configuration, or its default,
	// does not hold a valid value: a non-empty project and version holding
	// no slash, strings for the endpoint and the credentials, a single one
	// of the credentials file and JSON, a known credentials type, an
	// endpoint when insecure, a bool insecure, a positive timeout and a
	// non-negative cache ttl.
	ErrInvalidField = errors.New("invalid gcpsm secret store field")

	// ErrClient is the error wrapped, along with the error of the Google
	// Cloud client, by the error returned from the creator when the client
	// cannot be created, such as for credentials that cannot be loaded.
	ErrClient = errors.New("unable to create gcpsm secret store client")

	// ErrRequest is the error wrapped, along with the error of the Google
	// Cloud client, by the error returned from the stores when a read
	// fails, but for a secret not found, such as for credentials the
	// service refuses, a service that cannot be reached, or a timeout.
	ErrRequest = errors.New("unable to read gcpsm secret")

	// ErrResponse is the error wrapped by the error returned from the
	// stores when the payload read does not match its CRC32C checksum.
	ErrResponse = errors.New("invalid gcpsm response")

	// ErrFormat is the error wrapped by the error returned from the stores
	// when the field of a secret, or its fields, are asked for, and its
	// value is not a JSON object.
	ErrFormat = errors.New("gcpsm secret is not a JSON object")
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

// newErrClient returns the error wrapping ErrClient, joined with the cause
// when not nil, with the message and the ErrorFieldID context field.
func newErrClient(
	message string,
	id string,
	cause error,
) *flam.Error {
	err := ErrClient
	if cause != nil {
		err = fmt.Errorf("%w: %w", ErrClient, cause)
	}
	return flam.NewWrappedError(err, message).
		With(ErrorFieldID, id)
}

// newErrInvalidKey returns the error wrapping secrets.ErrInvalidKey with the
// message and the ErrorFieldID and ErrorFieldKey context fields.
func newErrInvalidKey(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(secrets.ErrInvalidKey, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key)
}

// newErrNotFound returns the error wrapping secrets.ErrNotFound with the
// message and the ErrorFieldID and ErrorFieldKey context fields.
func newErrNotFound(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(secrets.ErrNotFound, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key)
}

// newErrRequest returns the error wrapping ErrRequest, joined with the
// cause, with the message and the ErrorFieldID and ErrorFieldKey context
// fields.
func newErrRequest(
	message string,
	id string,
	key string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRequest, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key)
}

// newErrResponse returns the error wrapping ErrResponse with the message and
// the ErrorFieldID and ErrorFieldKey context fields.
func newErrResponse(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(ErrResponse, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key)
}

// newErrFormat returns the error wrapping ErrFormat with the message and the
// ErrorFieldID and ErrorFieldKey context fields.
func newErrFormat(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(ErrFormat, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key)
}
