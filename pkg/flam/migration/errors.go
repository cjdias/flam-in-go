package migration

import (
	"errors"
	"fmt"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// migrator creator when a field of the migrator configuration, or its
	// default, does not hold an id: a non-empty connection id, a non-empty
	// group, and a logger adaptor id.
	ErrInvalidField = errors.New("invalid migrator field")

	// ErrConnection is the error wrapped, along with the error of the
	// [flam.IDatabaseConnectionFactory], by the error returned from the
	// migrator creator when the connection cannot be taken from the
	// factory.
	ErrConnection = errors.New("unable to get migrator connection")

	// ErrLogger is the error wrapped, along with the error of the
	// [flam.IMigrationLoggerAdaptorFactory], by the error returned from the
	// migrator creator when the logger adaptor cannot be taken from the
	// factory.
	ErrLogger = errors.New("unable to get migrator logger adaptor")

	// ErrNilConnection is the error wrapped by the error returned from
	// [NewMigrator] when the connection is nil.
	ErrNilConnection = errors.New("nil migrator connection")

	// ErrNilClock is the error wrapped by the error returned from
	// [NewMigrator] when the clock is nil.
	ErrNilClock = errors.New("nil migrator clock")

	// ErrNilMigration is the error wrapped by the error returned from
	// [NewMigrator], and from the migrator creator, when a migration is
	// nil.
	ErrNilMigration = errors.New("nil migration")

	// ErrForeignGroup is the error wrapped by the error returned from
	// [NewMigrator] when a migration is not of the group of the migrator.
	ErrForeignGroup = errors.New("migration of another group")

	// ErrDuplicateMigration is the error wrapped by the error returned
	// from [NewMigrator] when two migrations have the same id.
	ErrDuplicateMigration = errors.New("duplicate migration id")

	// ErrUnknownDependency is the error wrapped by the error returned from
	// [NewMigrator] when a migration depends on an id that is not the one
	// of a migration of the group.
	ErrUnknownDependency = errors.New("unknown migration dependency")

	// ErrDependencyCycle is the error wrapped by the error returned from
	// [NewMigrator] when migrations depend on one another in a cycle.
	ErrDependencyCycle = errors.New("migration dependency cycle")

	// ErrRecords is the error wrapped, along with the error of the
	// database, by the errors returned when the table of the applied
	// migrations cannot be created, read or written.
	ErrRecords = errors.New("unable to access the migration records")

	// ErrNoPending is the error wrapped by the error returned from the Up
	// method of a migrator when every migration is applied.
	ErrNoPending = errors.New("no pending migration")

	// ErrNoInstalled is the error wrapped by the error returned from the
	// Down method of a migrator when no migration is applied.
	ErrNoInstalled = errors.New("no installed migration")

	// ErrUnknownMigration is the error wrapped by the error returned from
	// the Down method of a migrator when the last migration applied is not
	// one of its migrations anymore.
	ErrUnknownMigration = errors.New("unknown installed migration")

	// ErrUp is the error wrapped, along with the error of the migration or
	// of the database, by the error returned when a migration cannot be
	// applied.
	ErrUp = errors.New("unable to apply migration")

	// ErrDown is the error wrapped, along with the error of the migration
	// or of the database, by the error returned when a migration cannot be
	// reverted.
	ErrDown = errors.New("unable to revert migration")

	// ErrIrreversible is the error wrapped by the error returned from the
	// Down method of a migration returned by [NewMigration] without down
	// function.
	ErrIrreversible = errors.New("irreversible migration")

	// ErrFile is the error wrapped, along with the error of the file
	// system or of the database, by the error returned when the SQL file
	// of a migration returned by [NewFileMigration] cannot be read or run.
	ErrFile = errors.New("unable to run migration file")

	// ErrLock is the error wrapped, along with the error of the database,
	// by the error returned when a migrator cannot take the advisory lock
	// of its group, on PostgreSQL and MySQL, before applying or reverting
	// migrations.
	ErrLock = errors.New("unable to lock the migrations")

	// ErrLockTimeout is the error wrapped, along with ErrLock, by the
	// error returned when a migrator waited for the advisory lock of its
	// group, held by another migrator, for its lock timeout, as set by
	// [ConfigFieldLockTimeout], without taking it.
	ErrLockTimeout = errors.New("migration lock wait timed out")

	// errLockRefused is the cause of the ErrLock error when MySQL does not
	// grant the lock.
	errLockRefused = errors.New("lock not granted")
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

// newErrConnection returns the error wrapping ErrConnection, joined with
// the error of the factory, with the message and the ErrorFieldID and
// ErrorFieldConnection context fields.
func newErrConnection(
	message string,
	id string,
	connection string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrConnection, err), message).
		With(ErrorFieldID, id).
		With(ErrorFieldConnection, connection)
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

// newErrNilConnection returns the error wrapping ErrNilConnection with the message and
// the ErrorFieldID and ErrorFieldGroup context fields.
func newErrNilConnection(
	message string,
	id string,
	group string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilConnection, message).
		With(ErrorFieldID, id).
		With(ErrorFieldGroup, group)
}

// newErrNilClock returns the error wrapping ErrNilClock with the message and
// the ErrorFieldID and ErrorFieldGroup context fields.
func newErrNilClock(
	message string,
	id string,
	group string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilClock, message).
		With(ErrorFieldID, id).
		With(ErrorFieldGroup, group)
}

// newErrNilMigration returns the error wrapping ErrNilMigration with the message and
// the ErrorFieldID and ErrorFieldGroup context fields.
func newErrNilMigration(
	message string,
	id string,
	group string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilMigration, message).
		With(ErrorFieldID, id).
		With(ErrorFieldGroup, group)
}

// newErrForeignGroup returns the error wrapping ErrForeignGroup with the message and
// the ErrorFieldID, ErrorFieldGroup and ErrorFieldMigration context
// fields.
func newErrForeignGroup(
	message string,
	id string,
	group string,
	migration string,
) *flam.Error {
	return flam.NewWrappedError(ErrForeignGroup, message).
		With(ErrorFieldID, id).
		With(ErrorFieldGroup, group).
		With(ErrorFieldMigration, migration)
}

// newErrDuplicateMigration returns the error wrapping ErrDuplicateMigration with the message and
// the ErrorFieldID, ErrorFieldGroup and ErrorFieldMigration context
// fields.
func newErrDuplicateMigration(
	message string,
	id string,
	group string,
	migration string,
) *flam.Error {
	return flam.NewWrappedError(ErrDuplicateMigration, message).
		With(ErrorFieldID, id).
		With(ErrorFieldGroup, group).
		With(ErrorFieldMigration, migration)
}

// newErrUnknownDependency returns the error wrapping ErrUnknownDependency
// with the message and the ErrorFieldID, ErrorFieldGroup,
// ErrorFieldMigration and ErrorFieldDependency context fields.
func newErrUnknownDependency(
	message string,
	id string,
	group string,
	migration string,
	dependency string,
) *flam.Error {
	return flam.NewWrappedError(ErrUnknownDependency, message).
		With(ErrorFieldID, id).
		With(ErrorFieldGroup, group).
		With(ErrorFieldMigration, migration).
		With(ErrorFieldDependency, dependency)
}

// newErrDependencyCycle returns the error wrapping ErrDependencyCycle with
// the message and the ErrorFieldID, ErrorFieldGroup and
// ErrorFieldMigrations context fields.
func newErrDependencyCycle(
	message string,
	id string,
	group string,
	migrations []string,
) *flam.Error {
	return flam.NewWrappedError(ErrDependencyCycle, message).
		With(ErrorFieldID, id).
		With(ErrorFieldGroup, group).
		With(ErrorFieldMigrations, migrations)
}

// newErrRecords returns the error wrapping ErrRecords, joined with the
// error of the database, with the message and the ErrorFieldID and
// ErrorFieldGroup context fields.
func newErrRecords(
	message string,
	id string,
	group string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRecords, err), message).
		With(ErrorFieldID, id).
		With(ErrorFieldGroup, group)
}

// newErrLock returns the error wrapping ErrLock, joined with the error of
// the database, with the message and the ErrorFieldID and ErrorFieldGroup
// context fields.
func newErrLock(
	message string,
	id string,
	group string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrLock, err), message).
		With(ErrorFieldID, id).
		With(ErrorFieldGroup, group)
}

// newErrLockTimeout returns the error wrapping ErrLock and ErrLockTimeout
// with the message and the ErrorFieldID, ErrorFieldGroup and
// ErrorFieldTimeout context fields.
func newErrLockTimeout(
	message string,
	id string,
	group string,
	timeout time.Duration,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrLock, ErrLockTimeout), message).
		With(ErrorFieldID, id).
		With(ErrorFieldGroup, group).
		With(ErrorFieldTimeout, timeout)
}

// newErrNoPending returns the error wrapping ErrNoPending with the message and
// the ErrorFieldID and ErrorFieldGroup context fields.
func newErrNoPending(
	message string,
	id string,
	group string,
) *flam.Error {
	return flam.NewWrappedError(ErrNoPending, message).
		With(ErrorFieldID, id).
		With(ErrorFieldGroup, group)
}

// newErrNoInstalled returns the error wrapping ErrNoInstalled with the message and
// the ErrorFieldID and ErrorFieldGroup context fields.
func newErrNoInstalled(
	message string,
	id string,
	group string,
) *flam.Error {
	return flam.NewWrappedError(ErrNoInstalled, message).
		With(ErrorFieldID, id).
		With(ErrorFieldGroup, group)
}

// newErrUnknownMigration returns the error wrapping ErrUnknownMigration with the message and
// the ErrorFieldID, ErrorFieldGroup and ErrorFieldMigration context
// fields.
func newErrUnknownMigration(
	message string,
	id string,
	group string,
	migration string,
) *flam.Error {
	return flam.NewWrappedError(ErrUnknownMigration, message).
		With(ErrorFieldID, id).
		With(ErrorFieldGroup, group).
		With(ErrorFieldMigration, migration)
}

// newErrUp returns the error wrapping ErrUp, joined with the error
// of the migration or of the database, with the message and the
// ErrorFieldID, ErrorFieldGroup and ErrorFieldMigration context fields.
func newErrUp(
	message string,
	id string,
	group string,
	migration string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrUp, err), message).
		With(ErrorFieldID, id).
		With(ErrorFieldGroup, group).
		With(ErrorFieldMigration, migration)
}

// newErrDown returns the error wrapping ErrDown, joined with the error
// of the migration or of the database, with the message and the
// ErrorFieldID, ErrorFieldGroup and ErrorFieldMigration context fields.
func newErrDown(
	message string,
	id string,
	group string,
	migration string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrDown, err), message).
		With(ErrorFieldID, id).
		With(ErrorFieldGroup, group).
		With(ErrorFieldMigration, migration)
}

// newErrIrreversible returns the error wrapping ErrIrreversible with the
// message and the ErrorFieldMigration context field.
func newErrIrreversible(
	message string,
	migration string,
) *flam.Error {
	return flam.NewWrappedError(ErrIrreversible, message).
		With(ErrorFieldMigration, migration)
}

// newErrFile returns the error wrapping ErrFile, joined with err, with the
// message and the ErrorFieldMigration and ErrorFieldPath context fields.
func newErrFile(
	message string,
	migration string,
	path string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrFile, err), message).
		With(ErrorFieldMigration, migration).
		With(ErrorFieldPath, path)
}

// newErrBoot returns the error wrapping the error of a migrator when the
// application boots, with the message and the ErrorFieldID context field.
func newErrBoot(
	message string,
	id string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(err, message).
		With(ErrorFieldID, id)
}
