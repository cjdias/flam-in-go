package base

import (
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/outbox"
)

// NewErrAdd returns the error wrapping outbox.ErrAdd, joined with the
// cause, with the message and the outbox.ErrorFieldTopic context field.
func NewErrAdd(
	message string,
	topic string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", outbox.ErrAdd, cause), message).
		With(outbox.ErrorFieldTopic, topic)
}

// NewErrBroker returns the error wrapping outbox.ErrBroker, joined with
// the cause, with the message and the outbox.ErrorFieldID and
// outbox.ErrorFieldBroker context fields.
func NewErrBroker(
	message string,
	id string,
	broker string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", outbox.ErrBroker, cause), message).
		With(outbox.ErrorFieldID, id).
		With(outbox.ErrorFieldBroker, broker)
}

// NewErrRunning returns the error wrapping outbox.ErrRunning with the
// message and the outbox.ErrorFieldID context field.
func NewErrRunning(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(outbox.ErrRunning, message).
		With(outbox.ErrorFieldID, id)
}

// newErrNilTx returns the error wrapping outbox.ErrNilTx with the message
// and the outbox.ErrorFieldTopic context field.
func newErrNilTx(
	message string,
	topic string,
) *flam.Error {
	return flam.NewWrappedError(outbox.ErrNilTx, message).
		With(outbox.ErrorFieldTopic, topic)
}

// newErrInvalidTopic returns the error wrapping outbox.ErrInvalidTopic with
// the message and the outbox.ErrorFieldTopic context field.
func newErrInvalidTopic(
	message string,
	topic string,
) *flam.Error {
	return flam.NewWrappedError(outbox.ErrInvalidTopic, message).
		With(outbox.ErrorFieldTopic, topic)
}

// newErrEncode returns the error wrapping outbox.ErrEncode, joined with the
// cause, with the message and the outbox.ErrorFieldTopic context field.
func newErrEncode(
	message string,
	topic string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", outbox.ErrEncode, cause), message).
		With(outbox.ErrorFieldTopic, topic)
}

// newErrDecode returns the error wrapping outbox.ErrDecode, joined with the
// cause, with the message and the outbox.ErrorFieldID,
// outbox.ErrorFieldMessage and outbox.ErrorFieldTopic context fields.
func newErrDecode(
	message string,
	id string,
	msg any,
	topic string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", outbox.ErrDecode, cause), message).
		With(outbox.ErrorFieldID, id).
		With(outbox.ErrorFieldMessage, msg).
		With(outbox.ErrorFieldTopic, topic)
}

// newErrPublish returns the error wrapping outbox.ErrPublish, joined with
// the cause, with the message and the outbox.ErrorFieldID,
// outbox.ErrorFieldMessage, outbox.ErrorFieldTopic and
// outbox.ErrorFieldBroker context fields.
func newErrPublish(
	message string,
	id string,
	msg any,
	topic string,
	broker string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", outbox.ErrPublish, cause), message).
		With(outbox.ErrorFieldID, id).
		With(outbox.ErrorFieldMessage, msg).
		With(outbox.ErrorFieldTopic, topic).
		With(outbox.ErrorFieldBroker, broker)
}
