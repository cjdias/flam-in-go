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
	// group, a logger string, a list of interceptor ids, certificate and
	// key files both set or both unset, non-negative durations, a positive
	// health interval, positive message sizes and bools.
	ErrInvalidField = errors.New("invalid standard grpc server field")

	// ErrLogger is the error wrapped, along with the error of the
	// [flam.IGrpcLoggerAdaptorFactory], by the error returned from the
	// creator when the logger adaptor cannot be taken from the factory.
	ErrLogger = errors.New("unable to get standard grpc server logger")

	// ErrInterceptor is the error wrapped, along with the error of the
	// [flam.IGrpcInterceptorFactory], by the error returned from the
	// creator when an interceptor cannot be taken from the factory.
	ErrInterceptor = errors.New("unable to get standard grpc server interceptor")

	// ErrCertificate is the error wrapped, along with the error of the
	// loading, by the error returned from the creator when the TLS
	// certificate cannot be loaded from its files.
	ErrCertificate = errors.New("unable to load standard grpc server certificate")

	// ErrRegister is the error wrapped, along with the error of the
	// register, by the error returned from the creator when a service
	// register of the group of the server fails to register its services,
	// or registers an invalid one.
	ErrRegister = errors.New("unable to register standard grpc server services")

	// ErrInvalidService is the error wrapped, along with ErrRegister, by
	// the error returned from the creator when a service is registered
	// twice, such as along with the health or the reflection services of
	// the server, or with an implementation not of its handler type, the
	// name of the service being held by [ErrorFieldService]. The server
	// of gRPC would end the process instead.
	ErrInvalidService = errors.New("invalid standard grpc server service")

	// ErrRunning is the error wrapped by the error returned from Run when
	// the server runs already.
	ErrRunning = errors.New("standard grpc server running")

	// ErrServe is the error wrapped, along with the error of the serving,
	// by the error returned from Run when the server cannot listen on its
	// address, or fails to serve.
	ErrServe = errors.New("unable to serve standard grpc server")

	// ErrShutdown is the error wrapped, along with
	// [context.DeadlineExceeded], by the error returned from Run or Close
	// when the calls under way do not end within the shutdown timeout,
	// their connections being closed.
	ErrShutdown = errors.New("unable to shut down standard grpc server")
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

// newErrLogger returns the error wrapping ErrLogger, joined with the error
// of the factory, with the message and the ErrorFieldID and
// ErrorFieldLogger context fields.
func newErrLogger(
	message string,
	id string,
	logger string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrLogger, err), message).
		With(ErrorFieldID, id).
		With(ErrorFieldLogger, logger)
}

// newErrInterceptor returns the error wrapping ErrInterceptor, joined with
// the error of the factory, with the message and the ErrorFieldID and
// ErrorFieldInterceptor context fields.
func newErrInterceptor(
	message string,
	id string,
	interceptor string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrInterceptor, err), message).
		With(ErrorFieldID, id).
		With(ErrorFieldInterceptor, interceptor)
}

// newErrCertificate returns the error wrapping ErrCertificate, joined with
// the error of the loading, with the message and the ErrorFieldID context
// field.
func newErrCertificate(
	message string,
	id string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrCertificate, err), message).
		With(ErrorFieldID, id)
}

// newErrRegister returns the error wrapping ErrRegister, joined with the
// error of the register, with the message and the ErrorFieldID context
// field.
func newErrRegister(
	message string,
	id string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRegister, err), message).
		With(ErrorFieldID, id)
}

// newErrInvalidService returns the error wrapping ErrRegister, joined with
// ErrInvalidService, with the message and the ErrorFieldID and
// ErrorFieldService context fields.
func newErrInvalidService(
	message string,
	id string,
	service string,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRegister, ErrInvalidService), message).
		With(ErrorFieldID, id).
		With(ErrorFieldService, service)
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

// newErrServe returns the error wrapping ErrServe, joined with the error of
// the serving when not nil, with the message and the ErrorFieldID and
// ErrorFieldAddress context fields.
func newErrServe(
	message string,
	id string,
	address string,
	err error,
) *flam.Error {
	cause := ErrServe
	if err != nil {
		cause = fmt.Errorf("%w: %w", ErrServe, err)
	}
	return flam.NewWrappedError(cause, message).
		With(ErrorFieldID, id).
		With(ErrorFieldAddress, address)
}

// newErrShutdown returns the error wrapping ErrShutdown, joined with the
// error ending the wait, with the message and the ErrorFieldID context
// field.
func newErrShutdown(
	message string,
	id string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrShutdown, err), message).
		With(ErrorFieldID, id)
}
