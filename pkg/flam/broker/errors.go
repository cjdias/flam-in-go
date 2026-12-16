package broker

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrClosed is the error wrapped by the errors returned from the
	// Publish and Subscribe methods of a closed broker.
	ErrClosed = errors.New("broker closed")

	// ErrInvalidTopic is the error wrapped by the errors returned from the
	// Publish and Subscribe methods of a broker when the topic is empty.
	ErrInvalidTopic = errors.New("invalid broker topic")

	// ErrNilHandler is the error wrapped by the errors returned from the
	// Subscribe method of a broker, [SubscribeJSON] and [NewProcess] when
	// the handler is nil.
	ErrNilHandler = errors.New("nil broker handler")

	// ErrNilBroker is the error wrapped by the errors returned from
	// [PublishJSON], [SubscribeJSON] and [NewProcess] when the broker is
	// nil.
	ErrNilBroker = errors.New("nil broker")

	// ErrPublish is the error wrapped, along with the error of the
	// backend, by the error returned from the Publish method of a broker
	// when the backend refuses the message.
	ErrPublish = errors.New("unable to publish broker message")

	// ErrSubscribe is the error wrapped, along with the error of the
	// backend, by the error returned from the Subscribe method of a broker
	// when the backend refuses the subscription.
	ErrSubscribe = errors.New("unable to subscribe to broker topic")

	// ErrReceive is the error wrapped, along with the error of the
	// backend, by the error ending a subscription, returned by its Err
	// method, when receiving its messages fails.
	ErrReceive = errors.New("unable to receive broker message")

	// ErrRegister is the error wrapped, along with the error of the
	// Prometheus registerer, by the error returned from the creator of a
	// broker driver when the metrics of the broker cannot be registered,
	// such as when its namespace is not a valid metric name, or when other
	// metrics of the same names are registered.
	ErrRegister = errors.New("unable to register broker metrics")

	// ErrHandlerPanic is the error wrapped, joined with the panic value
	// when it is an error, by the error a broker driver takes as returned
	// by a handler that panicked, which leaves the message
	// unacknowledged.
	ErrHandlerPanic = errors.New("broker handler panicked")

	// ErrEncode is the error wrapped, along with the error of the encoder,
	// by the error returned from [PublishJSON] when the value cannot be
	// encoded.
	ErrEncode = errors.New("unable to encode broker message")

	// ErrDecode is the error wrapped, along with the error of the decoder,
	// by the error the handler of [SubscribeJSON] returns, without calling
	// the typed handler, when a payload cannot be decoded. The drivers
	// acknowledge the message of a handler returning an error wrapping it,
	// as a failure that delivering the message again would not cure,
	// counting it as [ResultDropped]: a raw handler may wrap it to drop a
	// message it can never handle.
	ErrDecode = errors.New("unable to decode broker message")

	// ErrRunning is the error wrapped by the error returned from the Run
	// method of a process of [NewProcess] when it runs already.
	ErrRunning = errors.New("broker process running")
)

// newErrNilBroker returns the error wrapping ErrNilBroker with the message
// and the ErrorFieldTopic context field.
func newErrNilBroker(
	message string,
	topic string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilBroker, message).
		With(ErrorFieldTopic, topic)
}

// newErrNilBrokerProcess returns the error wrapping ErrNilBroker with the
// message and the ErrorFieldID and ErrorFieldTopic context fields of a
// process.
func newErrNilBrokerProcess(
	message string,
	id string,
	topic string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilBroker, message).
		With(ErrorFieldID, id).
		With(ErrorFieldTopic, topic)
}

// newErrNilHandler returns the error wrapping ErrNilHandler with the
// message and the ErrorFieldTopic context field.
func newErrNilHandler(
	message string,
	topic string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilHandler, message).
		With(ErrorFieldTopic, topic)
}

// newErrNilHandlerProcess returns the error wrapping ErrNilHandler with
// the message and the ErrorFieldID and ErrorFieldTopic context fields of a
// process.
func newErrNilHandlerProcess(
	message string,
	id string,
	topic string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilHandler, message).
		With(ErrorFieldID, id).
		With(ErrorFieldTopic, topic)
}

// newErrEncode returns the error wrapping ErrEncode, joined with the
// cause, with the message and the ErrorFieldTopic context field.
func newErrEncode(
	message string,
	topic string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrEncode, cause), message).
		With(ErrorFieldTopic, topic)
}

// newErrDecode returns the error wrapping ErrDecode, joined with the
// cause, with the message and the ErrorFieldTopic and ErrorFieldMessage
// context fields.
func newErrDecode(
	message string,
	topic string,
	messageID string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrDecode, cause), message).
		With(ErrorFieldTopic, topic).
		With(ErrorFieldMessage, messageID)
}

// newErrRunning returns the error wrapping ErrRunning with the message and
// the ErrorFieldID and ErrorFieldTopic context fields.
func newErrRunning(
	message string,
	id string,
	topic string,
) *flam.Error {
	return flam.NewWrappedError(ErrRunning, message).
		With(ErrorFieldID, id).
		With(ErrorFieldTopic, topic)
}
