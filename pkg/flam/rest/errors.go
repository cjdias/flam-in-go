package rest

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrNilMiddleware is the error wrapped by the error returned from
	// [NewRouter] when one of its middlewares is nil.
	ErrNilMiddleware = errors.New("nil rest middleware")

	// ErrInvalidEndpoint is the error wrapped by the error returned from
	// the Handle method of a router when the endpoint has no pattern, an
	// invalid pattern, or a pattern conflicting with the pattern of
	// another endpoint, a status out of the 200 to 599 range, other than
	// 0, or a nil handler, the field being held by [ErrorFieldField].
	ErrInvalidEndpoint = errors.New("invalid rest endpoint")

	// ErrMiddleware is the error wrapped by the error returned from
	// [NewRouter], and from the Handle method of a router, when a
	// middleware wraps the handler of the requests matching no pattern, or
	// of the endpoint, into a nil handler.
	ErrMiddleware = errors.New("rest middleware returned no handler")

	// ErrNotFound is the error of the envelope answering, with a 404
	// status, a request whose path matches the pattern of no endpoint of a
	// [Router].
	ErrNotFound = errors.New("rest route not found")

	// ErrMethodNotAllowed is the error of the envelope answering, with a
	// 405 status, a request whose path matches the pattern of an endpoint
	// of a [Router], but not its method.
	ErrMethodNotAllowed = errors.New("rest method not allowed")

	// ErrServer is the error wrapped, along with the error of the
	// [flam.IRestServerFactory], by the error of the container when a
	// server cannot be created to be added to the kennel.
	ErrServer = errors.New("unable to get rest server")

	// ErrDecode is the error wrapped, along with the error of the decoder,
	// by the errors returned from [DecodePath], [DecodeQuery] and
	// [DecodeJSON], the part of the request being held by
	// [ErrorFieldSource].
	ErrDecode = errors.New("invalid rest request")

	// ErrEncode is the error wrapped, along with the error of the encoder,
	// by the error returned from [WriteEnvelope] when the envelope cannot
	// be encoded, in which case nothing is written.
	ErrEncode = errors.New("unable to encode rest response")

	// ErrWrite is the error wrapped, along with the error of the response
	// writer, by the error returned from [WriteEnvelope] when the response
	// cannot be written.
	ErrWrite = errors.New("unable to write rest response")

	// ErrStream is the error wrapped, along with the error of the response
	// writer, by the errors returned from [NewEventStream] and the methods
	// of an [EventStream] when the response cannot be written or flushed.
	ErrStream = errors.New("unable to stream rest events")

	// ErrStreamDone is the error wrapped, along with the error of the
	// context, by the errors returned from the methods of an
	// [EventStream] once the context of its request is done, writing
	// nothing.
	ErrStreamDone = errors.New("rest event stream done")

	// ErrInvalidEvent is the error wrapped by the errors returned from the
	// methods of an [EventStream] given an event name or id holding a line
	// break, an id holding a NUL, a negative retry, or a JSON value that
	// cannot be encoded, along with the error of the encoder, writing
	// nothing, the field being held by [ErrorFieldField].
	ErrInvalidEvent = errors.New("invalid rest event")

	// ErrValidation is the error of the envelope returned by [Validate]
	// when the result of the validator holds no error of its own, such as
	// an envelope of no error, or a value of another type.
	ErrValidation = errors.New("rest request failed validation")

	// ErrNilValidator is the error of the envelope returned by [Validate]
	// when the validator is nil.
	ErrNilValidator = errors.New("nil rest validator")
)

// newErrNilMiddleware returns the error wrapping ErrNilMiddleware with the
// message.
func newErrNilMiddleware(
	message string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilMiddleware, message)
}

// newErrInvalidEndpoint returns the error wrapping ErrInvalidEndpoint,
// joined with the cause when not nil, with the message and the
// ErrorFieldEndpoint, ErrorFieldPattern and ErrorFieldField context fields.
func newErrInvalidEndpoint(
	message string,
	endpoint flam.RestEndpoint,
	field string,
	cause error,
) *flam.Error {
	err := ErrInvalidEndpoint
	if cause != nil {
		err = fmt.Errorf("%w: %w", ErrInvalidEndpoint, cause)
	}
	return flam.NewWrappedError(err, message).
		With(ErrorFieldEndpoint, endpoint.Id).
		With(ErrorFieldPattern, endpoint.Pattern).
		With(ErrorFieldField, field)
}

// newErrMiddleware returns the error wrapping ErrMiddleware with the
// message and the ErrorFieldEndpoint, ErrorFieldPattern and ErrorFieldID
// context fields.
func newErrMiddleware(
	message string,
	endpoint flam.RestEndpoint,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrMiddleware, message).
		With(ErrorFieldEndpoint, endpoint.Id).
		With(ErrorFieldPattern, endpoint.Pattern).
		With(ErrorFieldID, id)
}

// newErrServer returns the error wrapping ErrServer, joined with the cause,
// with the message and the ErrorFieldID context field.
func newErrServer(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrServer, cause), message).
		With(ErrorFieldID, id)
}

// newErrDecode returns the error wrapping ErrDecode, joined with the cause,
// with the message and the ErrorFieldSource context field.
func newErrDecode(
	message string,
	source string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrDecode, cause), message).
		With(ErrorFieldSource, source)
}

// newErrEncode returns the error wrapping ErrEncode, joined with the cause,
// with the message.
func newErrEncode(
	message string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrEncode, cause), message)
}

// newErrWrite returns the error wrapping ErrWrite, joined with the cause,
// with the message.
func newErrWrite(
	message string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrWrite, cause), message)
}

// newErrStream returns the error wrapping ErrStream, joined with the cause,
// with the message.
func newErrStream(
	message string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrStream, cause), message)
}

// newErrStreamDone returns the error wrapping ErrStreamDone, joined with the
// cause, with the message.
func newErrStreamDone(
	message string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrStreamDone, cause), message)
}

// newErrInvalidEvent returns the error wrapping ErrInvalidEvent, joined
// with the cause when not nil, with the message and the ErrorFieldField
// context field.
func newErrInvalidEvent(
	message string,
	field string,
	cause error,
) *flam.Error {
	err := ErrInvalidEvent
	if cause != nil {
		err = fmt.Errorf("%w: %w", ErrInvalidEvent, cause)
	}
	return flam.NewWrappedError(err, message).
		With(ErrorFieldField, field)
}
