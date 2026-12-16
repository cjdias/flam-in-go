package standard

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the server configuration, or its default,
	// does not hold a value of the expected type: a non-empty address and
	// group, a logger string, a list of middleware ids, certificate and
	// key files both set or both unset, non-negative durations, a
	// shutdown timeout of more than 0 and a positive maximum header size,
	// or when the service id at
	// [github.com/cjdias/flam-in-go/pkg/flam/rest.ServiceIdConfigPath] is
	// not a whole number, the field then being that path.
	ErrInvalidField = errors.New("invalid standard rest server field")

	// ErrLogger is the error wrapped, along with the error of the
	// [flam.IRestLoggerAdaptorFactory], by the error returned from the
	// creator when the logger adaptor cannot be taken from the factory.
	ErrLogger = errors.New("unable to get standard rest server logger")

	// ErrMiddleware is the error wrapped, along with the error of the
	// [flam.IRestMiddlewareFactory], by the error returned from the
	// creator when a middleware cannot be taken from the factory.
	ErrMiddleware = errors.New("unable to get standard rest server middleware")

	// ErrCertificate is the error wrapped, along with the error of the
	// loading, by the error returned from the creator when the TLS
	// certificate cannot be loaded from its files.
	ErrCertificate = errors.New("unable to load standard rest server certificate")

	// ErrRegister is the error wrapped, along with the error of the
	// register, by the error returned from the creator when an endpoint
	// register of the group of the server fails to register its
	// endpoints.
	ErrRegister = errors.New("unable to register standard rest server endpoints")

	// ErrRunning is the error wrapped by the error returned from Run when
	// the server runs already.
	ErrRunning = errors.New("standard rest server running")

	// ErrServe is the error wrapped, along with the error of the serving,
	// by the error returned from Run when the server cannot listen on its
	// address, or fails to serve.
	ErrServe = errors.New("unable to serve standard rest server")

	// ErrShutdown is the error wrapped, along with the error of the
	// shutdown, by the error returned from Run or Close when the requests
	// under way do not end within the shutdown timeout, their connections
	// being closed.
	ErrShutdown = errors.New("unable to shut down standard rest server")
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

// newErrLogger returns the error wrapping ErrLogger, joined with the cause,
// with the message and the ErrorFieldID and ErrorFieldLogger context
// fields.
func newErrLogger(
	message string,
	id string,
	logger string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrLogger, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldLogger, logger)
}

// newErrMiddleware returns the error wrapping ErrMiddleware, joined with
// the cause, with the message and the ErrorFieldID and ErrorFieldMiddleware
// context fields, when a middleware cannot be taken from the factory.
func newErrMiddleware(
	message string,
	id string,
	middleware string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrMiddleware, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldMiddleware, middleware)
}

// newErrMiddlewareRouter returns the error wrapping ErrMiddleware, joined
// with the cause, with the message and the ErrorFieldID context field,
// when the router refuses the middlewares.
func newErrMiddlewareRouter(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrMiddleware, cause), message).
		With(ErrorFieldID, id)
}

// newErrCertificate returns the error wrapping ErrCertificate, joined with
// the cause, with the message and the ErrorFieldID context field.
func newErrCertificate(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrCertificate, cause), message).
		With(ErrorFieldID, id)
}

// newErrRegister returns the error wrapping ErrRegister, joined with the
// cause, with the message and the ErrorFieldID context field.
func newErrRegister(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRegister, cause), message).
		With(ErrorFieldID, id)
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

// newErrServe returns the error wrapping ErrServe, joined with the cause,
// with the message and the ErrorFieldID and ErrorFieldAddress context
// fields.
func newErrServe(
	message string,
	id string,
	address string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrServe, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldAddress, address)
}

// newErrShutdown returns the error wrapping ErrShutdown, joined with the
// cause, with the message and the ErrorFieldID context field.
func newErrShutdown(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrShutdown, cause), message).
		With(ErrorFieldID, id)
}
