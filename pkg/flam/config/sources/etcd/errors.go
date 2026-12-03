package etcd

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the source configuration, or its default,
	// does not hold a valid value: an int priority, a bool reload, a
	// non-empty list of non-empty string endpoints, a non-empty key, a bool
	// recursive, strings for the user name, the password, the parser and
	// the files, a parser unless recursive, a certificate file and a key
	// file set together, a duration, or duration string, timeout of zero or
	// more, and a bool skip_verify.
	ErrInvalidField = errors.New("invalid etcd config source field")

	// ErrParser is the error wrapped, along with the error of the
	// [flam.IConfigParserFactory], or ErrMissingFactory, by the error
	// returned from the creator when the parser cannot be taken from the
	// factory.
	ErrParser = errors.New("unable to get etcd config source parser")

	// ErrMissingFactory is the error wrapped, along with ErrParser, when
	// the container provides no [flam.IConfigParserFactory].
	ErrMissingFactory = errors.New("factory not provided by the container")

	// ErrTLS is the error wrapped, along with the error of the loading when
	// there is one, by the error returned from the creator when the file of
	// [ConfigFieldCAFile] cannot be read, or holds no PEM certificate, or
	// the client certificate cannot be loaded.
	ErrTLS = errors.New("unable to load etcd config source certificates")

	// ErrClient is the error wrapped, along with the error of the etcd
	// client, by the error returned from the creator when the client
	// cannot be created, such as for a user name and password the cluster
	// refuses.
	ErrClient = errors.New("unable to create etcd config source client")

	// ErrRequest is the error wrapped, along with the error of the etcd
	// client, by the error returned from the creator or Reload when a
	// request fails, such as for a timeout.
	ErrRequest = errors.New("etcd config request failed")

	// ErrMissingKey is the error wrapped by the error returned from the
	// creator or Reload when the key of a source that is not recursive does
	// not exist.
	ErrMissingKey = errors.New("etcd config key not found")

	// ErrParse is the error wrapped, along with the error of the parser, by
	// the error returned from the creator or Reload when a value cannot be
	// parsed.
	ErrParse = errors.New("unable to parse etcd config value")

	// ErrTree is the error wrapped, along with the error of the bag, by the
	// error returned from the creator or Reload when a key of the tree of a
	// recursive source cannot be stored at its path, such as for a key
	// holding an empty element, or one under a key holding a string.
	ErrTree = errors.New("unable to store etcd config key")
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

// newErrParser returns the error wrapping ErrParser, joined with the cause,
// with the message and the ErrorFieldID and ErrorFieldParser context
// fields.
func newErrParser(
	message string,
	id string,
	parser string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrParser, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldParser, parser)
}

// newErrTLS returns the error wrapping ErrTLS, joined with the cause, with
// the message and the ErrorFieldID context field.
func newErrTLS(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrTLS, cause), message).
		With(ErrorFieldID, id)
}

// newErrClient returns the error wrapping ErrClient, joined with the cause,
// with the message and the ErrorFieldID context field.
func newErrClient(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrClient, cause), message).
		With(ErrorFieldID, id)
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

// newErrMissingKey returns the error wrapping ErrMissingKey with the
// message and the ErrorFieldID and ErrorFieldKey context fields.
func newErrMissingKey(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(ErrMissingKey, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key)
}

// newErrParse returns the error wrapping ErrParse, joined with the cause,
// with the message and the ErrorFieldID, ErrorFieldKey and
// ErrorFieldParser context fields.
func newErrParse(
	message string,
	id string,
	key string,
	parser string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrParse, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key).
		With(ErrorFieldParser, parser)
}

// newErrTree returns the error wrapping ErrTree, joined with the cause, with
// the message and the ErrorFieldID and ErrorFieldKey context fields.
func newErrTree(
	message string,
	id string,
	key string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrTree, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key)
}

// errNoCertificate is the cause of the ErrTLS error of a CA file holding
// no PEM certificate.
var errNoCertificate = errors.New("no PEM certificate in the CA file")
