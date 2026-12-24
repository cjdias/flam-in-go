package database

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/outbox"
)

var (
	// ErrInvalidField is the error wrapped by the error of the creation of
	// a relay when a field of its configuration, or its default, does not
	// hold a value of the expected type and range.
	ErrInvalidField = errors.New("invalid database outbox relay field")

	// ErrConnection is the error wrapped, along with the error of the
	// [flam.IDatabaseConnectionFactory], by the error of the creation of a
	// relay when its database connection cannot be taken from the factory,
	// or when the container provides no factory.
	ErrConnection = errors.New("unable to get outbox relay connection")

	// ErrMigrate is the error wrapped, along with the error of gorm, by
	// the error of the creation of a relay, or of [Migrate], when the
	// [Table] table cannot be created or updated.
	ErrMigrate = errors.New("unable to migrate outbox table")

	// ErrClaim is the error wrapped, along with the error of gorm, by the
	// error a relay logs when it cannot claim the messages, polling again
	// later.
	ErrClaim = errors.New("unable to claim outbox messages")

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

// errNoConnectionFactory is the cause of the ErrConnection errors when the
// container provides no connection factory.
var errNoConnectionFactory = errors.New("no database connection factory, register the database bundle")

// newErrInvalidField returns the error wrapping ErrInvalidField with the
// message and the outbox.ErrorFieldID and ErrorFieldField context fields.
func newErrInvalidField(
	message string,
	id string,
	field string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidField, message).
		With(outbox.ErrorFieldID, id).
		With(ErrorFieldField, field)
}

// newErrConnection returns the error wrapping ErrConnection, joined with the
// cause, with the message and the outbox.ErrorFieldID and
// ErrorFieldConnection context fields.
func newErrConnection(
	message string,
	id string,
	connection string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrConnection, cause), message).
		With(outbox.ErrorFieldID, id).
		With(ErrorFieldConnection, connection)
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
// cause, with the message and the outbox.ErrorFieldID and
// ErrorFieldConnection context fields.
func newErrMigrateRelay(
	message string,
	id string,
	connection string,
	cause error,
) *flam.Error {
	return newErrMigrate(message, cause).
		With(outbox.ErrorFieldID, id).
		With(ErrorFieldConnection, connection)
}

// newErrClaim returns the error wrapping ErrClaim, joined with the cause,
// with the message and the outbox.ErrorFieldID context field.
func newErrClaim(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrClaim, cause), message).
		With(outbox.ErrorFieldID, id)
}

// newErrRecord returns the error wrapping ErrRecord, joined with the cause,
// with the message, the outbox.ErrorFieldID context field and the
// outbox.ErrorFieldMessage and outbox.ErrorFieldTopic context fields of the
// row.
func newErrRecord(
	message string,
	id string,
	row *Row,
	cause error,
) *flam.Error {
	return withRow(flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRecord, cause), message), id, row)
}

// newErrLeaseLost returns the error wrapping ErrLeaseLost with the message,
// the outbox.ErrorFieldID context field and the outbox.ErrorFieldMessage
// and outbox.ErrorFieldTopic context fields of the row.
func newErrLeaseLost(
	message string,
	id string,
	row *Row,
) *flam.Error {
	return withRow(flam.NewWrappedError(ErrLeaseLost, message), id, row)
}

// newErrCleanup returns the error wrapping ErrCleanup, joined with the
// cause, with the message and the outbox.ErrorFieldID context field.
func newErrCleanup(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrCleanup, cause), message).
		With(outbox.ErrorFieldID, id)
}

// withRow returns the error with the outbox.ErrorFieldID context field of
// the relay id and the outbox.ErrorFieldMessage and outbox.ErrorFieldTopic
// context fields of the row.
func withRow(
	err *flam.Error,
	id string,
	row *Row,
) *flam.Error {
	return err.
		With(outbox.ErrorFieldID, id).
		With(outbox.ErrorFieldMessage, row.ID).
		With(outbox.ErrorFieldTopic, row.Topic)
}
