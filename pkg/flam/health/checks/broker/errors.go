package broker

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the check configuration, or its default,
	// does not hold a value of the expected type: a kind read by
	// [github.com/cjdias/flam-in-go/pkg/flam/health.ParseKind], a
	// non-empty broker id and a topic.
	ErrInvalidField = errors.New("invalid broker health check field")

	// ErrNoFactory is the error wrapped by the error returned from the
	// creator when the container provides no [flam.IBrokerFactory], as
	// the bundle of [github.com/cjdias/flam-in-go/pkg/flam/broker] is not
	// registered.
	ErrNoFactory = errors.New("no broker factory")

	// ErrUnknownBroker is the error wrapped by the error returned from the
	// creator when the broker factory has no broker of the id.
	ErrUnknownBroker = errors.New("unknown broker")

	// ErrBroker is the error wrapped, along with the error of the broker
	// factory, by the error of a check when the broker cannot be taken.
	ErrBroker = errors.New("unable to get broker")

	// ErrPing is the error wrapped, along with the error of the ping, by
	// the error of a check when the broker, implementing
	// [flam.IHealthPinger], tells its backend does not answer.
	ErrPing = errors.New("unable to ping broker")

	// ErrPublish is the error wrapped, along with the error of the
	// publication, by the error of a check when the message cannot be
	// published on its topic.
	ErrPublish = errors.New("unable to publish on broker")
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

// newErrNoFactory returns the error wrapping ErrNoFactory with the message
// and the ErrorFieldID context field.
func newErrNoFactory(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrNoFactory, message).
		With(ErrorFieldID, id)
}

// newErrUnknownBroker returns the error wrapping ErrUnknownBroker with the
// message and the ErrorFieldID and ErrorFieldBroker context fields.
func newErrUnknownBroker(
	message string,
	id string,
	broker string,
) *flam.Error {
	return flam.NewWrappedError(ErrUnknownBroker, message).
		With(ErrorFieldID, id).
		With(ErrorFieldBroker, broker)
}

// newErrBroker returns the error wrapping ErrBroker, joined with the
// cause, with the message and the ErrorFieldID and ErrorFieldBroker
// context fields.
func newErrBroker(
	message string,
	id string,
	broker string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrBroker, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldBroker, broker)
}

// newErrPing returns the error wrapping ErrPing, joined with the cause,
// with the message and the ErrorFieldID and ErrorFieldBroker context
// fields.
func newErrPing(
	message string,
	id string,
	broker string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrPing, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldBroker, broker)
}

// newErrPublish returns the error wrapping ErrPublish, joined with the
// cause, with the message and the ErrorFieldID, ErrorFieldBroker and
// ErrorFieldTopic context fields.
func newErrPublish(
	message string,
	id string,
	broker string,
	topic string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrPublish, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldBroker, broker).
		With(ErrorFieldTopic, topic)
}
