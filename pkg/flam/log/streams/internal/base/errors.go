package base

import (
	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/log"
)

// newErrInvalidLevel returns the error wrapping log.ErrInvalidLevel with
// the message and the log.ErrorFieldID and log.ErrorFieldLevel context
// fields.
func newErrInvalidLevel(
	message string,
	id string,
	level flam.LogLevel,
) *flam.Error {
	return flam.NewWrappedError(log.ErrInvalidLevel, message).
		With(log.ErrorFieldID, id).
		With(log.ErrorFieldLevel, level)
}

// newErrInvalidChannel returns the error wrapping log.ErrInvalidChannel
// with the message and the log.ErrorFieldID and log.ErrorFieldChannel
// context fields.
func newErrInvalidChannel(
	message string,
	id string,
	channel string,
) *flam.Error {
	return flam.NewWrappedError(log.ErrInvalidChannel, message).
		With(log.ErrorFieldID, id).
		With(log.ErrorFieldChannel, channel)
}

// newErrStreamClosed returns the error wrapping log.ErrStreamClosed with
// the message and the log.ErrorFieldID context field.
func newErrStreamClosed(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(log.ErrStreamClosed, message).
		With(log.ErrorFieldID, id)
}

// newErrWrapped returns the error wrapping the error of the writer of a
// stream with the message and the log.ErrorFieldID context field.
func newErrWrapped(
	message string,
	id string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(err, message).
		With(log.ErrorFieldID, id)
}
