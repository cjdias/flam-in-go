package nats

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the broker configuration, or its default,
	// does not hold a value of the expected type and range, or when the
	// stream is missing with JetStream.
	ErrInvalidField = errors.New("invalid nats broker field")

	// ErrConnect is the error wrapped, along with the error of the client,
	// by the error returned from the creator when it cannot connect to the
	// server.
	ErrConnect = errors.New("unable to connect nats broker")

	// ErrStream is the error wrapped, along with the error of JetStream,
	// by the error returned from the creator when the stream cannot be
	// created or updated with its subjects.
	ErrStream = errors.New("unable to create nats broker stream")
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

// newErrConnect returns the error wrapping ErrConnect, joined with the cause,
// with the message and the ErrorFieldID and ErrorFieldURL context fields.
func newErrConnect(
	message string,
	id string,
	url string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrConnect, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldURL, url)
}

// newErrStream returns the error wrapping ErrStream, joined with the cause,
// with the message and the ErrorFieldID and ErrorFieldStream context fields.
func newErrStream(
	message string,
	id string,
	stream string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrStream, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldStream, stream)
}
