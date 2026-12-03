package base

import (
	"context"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/broker"
)

// NewErrRegister returns the error wrapping broker.ErrRegister, joined
// with the cause, with the message and the broker.ErrorFieldID context
// field.
func NewErrRegister(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", broker.ErrRegister, cause), message).
		With(broker.ErrorFieldID, id)
}

// NewErrPublish returns the error wrapping broker.ErrPublish, joined with
// the cause, with the message and the broker.ErrorFieldID and
// broker.ErrorFieldTopic context fields.
func NewErrPublish(
	message string,
	id string,
	topic string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", broker.ErrPublish, cause), message).
		With(broker.ErrorFieldID, id).
		With(broker.ErrorFieldTopic, topic)
}

// NewErrSubscribe returns the error wrapping broker.ErrSubscribe, joined
// with the cause, with the message and the broker.ErrorFieldID and
// broker.ErrorFieldTopic context fields.
func NewErrSubscribe(
	message string,
	id string,
	topic string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", broker.ErrSubscribe, cause), message).
		With(broker.ErrorFieldID, id).
		With(broker.ErrorFieldTopic, topic)
}

// ReceiveErr returns nil when the context is done, ending the subscription
// without error, or else the error, of the message, wrapping
// broker.ErrReceive, joined with the cause, with the id and topic context
// fields.
func ReceiveErr(
	ctx context.Context,
	message string,
	id string,
	topic string,
	cause error,
) error {
	if ctx.Err() != nil {
		return nil
	}
	return newErrReceive(message, id, topic, cause)
}

// newErrReceive returns the error wrapping broker.ErrReceive, joined with
// the cause, with the message and the broker.ErrorFieldID and
// broker.ErrorFieldTopic context fields.
func newErrReceive(
	message string,
	id string,
	topic string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", broker.ErrReceive, cause), message).
		With(broker.ErrorFieldID, id).
		With(broker.ErrorFieldTopic, topic)
}

// newErrClosed returns the error wrapping broker.ErrClosed with the
// message and the broker.ErrorFieldID and broker.ErrorFieldTopic context
// fields.
func newErrClosed(
	message string,
	id string,
	topic string,
) *flam.Error {
	return flam.NewWrappedError(broker.ErrClosed, message).
		With(broker.ErrorFieldID, id).
		With(broker.ErrorFieldTopic, topic)
}

// newErrInvalidTopic returns the error wrapping broker.ErrInvalidTopic
// with the message and the broker.ErrorFieldID and broker.ErrorFieldTopic
// context fields.
func newErrInvalidTopic(
	message string,
	id string,
	topic string,
) *flam.Error {
	return flam.NewWrappedError(broker.ErrInvalidTopic, message).
		With(broker.ErrorFieldID, id).
		With(broker.ErrorFieldTopic, topic)
}

// newErrNilHandler returns the error wrapping broker.ErrNilHandler with
// the message and the broker.ErrorFieldID and broker.ErrorFieldTopic
// context fields.
func newErrNilHandler(
	message string,
	id string,
	topic string,
) *flam.Error {
	return flam.NewWrappedError(broker.ErrNilHandler, message).
		With(broker.ErrorFieldID, id).
		With(broker.ErrorFieldTopic, topic)
}

// newErrHandlerPanic returns the error wrapping broker.ErrHandlerPanic,
// joined with the cause when not nil, with the message and the
// broker.ErrorFieldID, broker.ErrorFieldTopic, broker.ErrorFieldMessage,
// broker.ErrorFieldPanic and broker.ErrorFieldStack context fields.
func newErrHandlerPanic(
	message string,
	id string,
	topic string,
	messageID string,
	value any,
	stack string,
	cause error,
) *flam.Error {
	err := broker.ErrHandlerPanic
	if cause != nil {
		err = fmt.Errorf("%w: %w", broker.ErrHandlerPanic, cause)
	}
	return flam.NewWrappedError(err, message).
		With(broker.ErrorFieldID, id).
		With(broker.ErrorFieldTopic, topic).
		With(broker.ErrorFieldMessage, messageID).
		With(broker.ErrorFieldPanic, value).
		With(broker.ErrorFieldStack, stack)
}
