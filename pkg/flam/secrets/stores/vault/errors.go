package vault

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the store configuration, or its default,
	// does not hold a value of the expected type: an absolute http or https
	// address, a non-empty mount of valid elements, strings for the
	// namespace, the token and the files, a positive timeout, a
	// non-negative cache ttl and a skip_verify bool, or when no token is configured nor set in
	// [EnvToken], the field then being [ConfigFieldToken].
	ErrInvalidField = errors.New("invalid vault secret store field")

	// ErrCAFile is the error wrapped, along with the error of the reading
	// when there is one, by the error returned from the creator when the
	// file of [ConfigFieldCAFile] cannot be read, or holds no PEM
	// certificate.
	ErrCAFile = errors.New("unable to load vault certificate authorities")

	// ErrToken is the error wrapped, along with the error of the reading
	// when there is one, by the error returned from the stores when the
	// file of [ConfigFieldTokenFile] cannot be read, or is empty.
	ErrToken = errors.New("unable to read vault token file")

	// ErrRequest is the error wrapped, along with the error of the HTTP
	// client, by the error returned from the stores when a request fails,
	// such as for a server that cannot be reached, or a timeout.
	ErrRequest = errors.New("unable to send vault request")

	// ErrStatus is the error wrapped by the error returned from the stores
	// when a response has a status other than 200 and 404, such as 403 for
	// a token that is not allowed to read the secret.
	ErrStatus = errors.New("unexpected vault response status")

	// ErrResponse is the error wrapped, along with the error of the
	// decoding, by the error returned from the stores when a response body
	// is not the JSON of a KV version 2 secret.
	ErrResponse = errors.New("invalid vault response")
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

// newErrCAFile returns the error wrapping ErrCAFile, joined with the cause
// when not nil, with the message and the ErrorFieldID context field.
func newErrCAFile(
	message string,
	id string,
	cause error,
) *flam.Error {
	err := ErrCAFile
	if cause != nil {
		err = fmt.Errorf("%w: %w", ErrCAFile, cause)
	}
	return flam.NewWrappedError(err, message).
		With(ErrorFieldID, id)
}

// newErrToken returns the error wrapping ErrToken, joined with the cause,
// with the message and the ErrorFieldID and ErrorFieldKey context fields.
func newErrToken(
	message string,
	id string,
	key string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrToken, cause), message).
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

// newErrStatus returns the error wrapping ErrStatus with the message and the
// ErrorFieldID, ErrorFieldKey and ErrorFieldStatus context fields.
func newErrStatus(
	message string,
	id string,
	key string,
	status int,
) *flam.Error {
	return flam.NewWrappedError(ErrStatus, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key).
		With(ErrorFieldStatus, status)
}

// newErrResponse returns the error wrapping ErrResponse, joined with the
// cause, with the message and the ErrorFieldID and ErrorFieldKey context
// fields.
func newErrResponse(
	message string,
	id string,
	key string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrResponse, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key)
}
