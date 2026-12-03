package outbox

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrNilTx is the error wrapped by the error returned from [Add] and
	// [AddJSON] when the transaction is nil.
	ErrNilTx = errors.New("nil outbox transaction")

	// ErrInvalidTopic is the error wrapped by the error returned from
	// [Add] and [AddJSON] when the topic is empty.
	ErrInvalidTopic = errors.New("invalid outbox topic")

	// ErrEncode is the error wrapped, along with the error of the encoder,
	// by the error returned from [AddJSON] when the value cannot be
	// encoded.
	ErrEncode = errors.New("unable to encode outbox message")

	// ErrAdd is the error wrapped, along with the error of gorm, by the
	// error returned from [Add] and [AddJSON] when the message cannot be
	// stored.
	ErrAdd = errors.New("unable to add outbox message")

	// ErrMigrate is the error wrapped, along with the error of gorm, by
	// the error of the creation of a relay, or of [Migrate], when the
	// [Table] table cannot be created or updated.
	ErrMigrate = errors.New("unable to migrate outbox table")

	// ErrInvalidField is the error wrapped by the error of the creation of
	// a relay when its configuration is not a bag, or when a field of it,
	// or its default, does not hold a value of the expected type and
	// range.
	ErrInvalidField = errors.New("invalid outbox relay field")

	// ErrConnection is the error wrapped, along with the error of the
	// [flam.IDatabaseConnectionFactory], by the error of the creation of a
	// relay when its database connection cannot be taken from the factory,
	// or when the container provides no factory.
	ErrConnection = errors.New("unable to get outbox relay connection")

	// ErrBroker is the error wrapped, along with the error of the
	// [flam.IBrokerFactory], by the error of the creation of a relay when
	// its broker cannot be taken from the factory, or when the container
	// provides no factory.
	ErrBroker = errors.New("unable to get outbox relay broker")

	// ErrRunning is the error wrapped by the error returned from the Run
	// method of a relay when it runs already.
	ErrRunning = errors.New("outbox relay running")

	// ErrClaim is the error wrapped, along with the error of gorm, by the
	// error a relay logs when it cannot claim the messages, polling again
	// later.
	ErrClaim = errors.New("unable to claim outbox messages")

	// ErrDecode is the error wrapped, along with the error of the decoder,
	// by the error a relay logs when the headers of a message cannot be
	// decoded, the message being retried as when the broker refuses it.
	ErrDecode = errors.New("unable to decode outbox message headers")

	// ErrPublish is the error wrapped, along with the error of the broker,
	// by the error a relay logs when the broker refuses a message, which
	// is retried after a backoff.
	ErrPublish = errors.New("unable to publish outbox message")

	// ErrRecord is the error wrapped, along with the error of gorm, by the
	// error a relay logs when it cannot record the outcome of a message,
	// which is published again once its lease expires.
	ErrRecord = errors.New("unable to record outbox message outcome")

	// ErrLeaseLost is the error wrapped by the error a relay logs when the
	// message it published was claimed by another relay, as its lease
	// expired.
	ErrLeaseLost = errors.New("outbox message lease lost")

	// ErrCleanup is the error wrapped, along with the error of gorm, by
	// the error a relay logs when it cannot delete the sent messages past
	// their retention.
	ErrCleanup = errors.New("unable to clean up outbox messages")
)

// newErrNilTx returns the error wrapping ErrNilTx with the message and the
// ErrorFieldTopic context field.
func newErrNilTx(
	message string,
	topic string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilTx, message).
		With(ErrorFieldTopic, topic)
}

// newErrInvalidTopic returns the error wrapping ErrInvalidTopic with the
// message and the ErrorFieldTopic context field.
func newErrInvalidTopic(
	message string,
	topic string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidTopic, message).
		With(ErrorFieldTopic, topic)
}

// newErrEncode returns the error wrapping ErrEncode, joined with the cause,
// with the message and the ErrorFieldTopic context field.
func newErrEncode(
	message string,
	topic string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrEncode, cause), message).
		With(ErrorFieldTopic, topic)
}

// newErrAdd returns the error wrapping ErrAdd, joined with the cause, with
// the message and the ErrorFieldTopic context field.
func newErrAdd(
	message string,
	topic string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrAdd, cause), message).
		With(ErrorFieldTopic, topic)
}

// newErrMigrate returns the error wrapping ErrMigrate, joined with the
// cause, with the message.
func newErrMigrate(
	message string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrMigrate, cause), message)
}

// newErrMigrateRelay returns the error wrapping ErrMigrate, joined with the
// cause, with the message and the ErrorFieldID and ErrorFieldConnection
// context fields.
func newErrMigrateRelay(
	message string,
	id string,
	connection string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrMigrate, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldConnection, connection)
}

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

// newErrConnection returns the error wrapping ErrConnection, joined with the
// cause, with the message and the ErrorFieldID and ErrorFieldConnection
// context fields.
func newErrConnection(
	message string,
	id string,
	connection string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrConnection, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldConnection, connection)
}

// newErrBroker returns the error wrapping ErrBroker, joined with the cause,
// with the message and the ErrorFieldID and ErrorFieldBroker context fields.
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

// newErrRunning returns the error wrapping ErrRunning with the message and
// the ErrorFieldID context field.
func newErrRunning(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrRunning, message).
		With(ErrorFieldID, id)
}

// newErrClaim returns the error wrapping ErrClaim, joined with the cause,
// with the message and the ErrorFieldID context field.
func newErrClaim(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrClaim, cause), message).
		With(ErrorFieldID, id)
}

// newErrDecode returns the error wrapping ErrDecode, joined with the cause,
// with the message, the ErrorFieldID context field and the ErrorFieldMessage
// and ErrorFieldTopic context fields of the row.
func newErrDecode(
	message string,
	id string,
	row *Row,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrDecode, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldMessage, row.ID).
		With(ErrorFieldTopic, row.Topic)
}

// newErrPublish returns the error wrapping ErrPublish, joined with the
// cause, with the message, the ErrorFieldID context field and the
// ErrorFieldMessage and ErrorFieldTopic context fields of the row and the
// ErrorFieldBroker context field.
func newErrPublish(
	message string,
	id string,
	row *Row,
	broker string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrPublish, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldMessage, row.ID).
		With(ErrorFieldTopic, row.Topic).
		With(ErrorFieldBroker, broker)
}

// newErrRecord returns the error wrapping ErrRecord, joined with the cause,
// with the message, the ErrorFieldID context field and the ErrorFieldMessage
// and ErrorFieldTopic context fields of the row.
func newErrRecord(
	message string,
	id string,
	row *Row,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRecord, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldMessage, row.ID).
		With(ErrorFieldTopic, row.Topic)
}

// newErrLeaseLost returns the error wrapping ErrLeaseLost with the message,
// the ErrorFieldID context field and the ErrorFieldMessage and
// ErrorFieldTopic context fields of the row.
func newErrLeaseLost(
	message string,
	id string,
	row *Row,
) *flam.Error {
	return flam.NewWrappedError(ErrLeaseLost, message).
		With(ErrorFieldID, id).
		With(ErrorFieldMessage, row.ID).
		With(ErrorFieldTopic, row.Topic)
}

// newErrCleanup returns the error wrapping ErrCleanup, joined with the
// cause, with the message and the ErrorFieldID context field.
func newErrCleanup(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrCleanup, cause), message).
		With(ErrorFieldID, id)
}
