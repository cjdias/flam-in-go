package disk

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
	// non-empty disk id and a non-empty path.
	ErrInvalidField = errors.New("invalid disk health check field")

	// ErrNoFactory is the error wrapped by the error returned from the
	// creator when the container provides no [flam.IDiskFactory], as the
	// bundle of [github.com/cjdias/flam-in-go/pkg/flam/disk] is not
	// registered.
	ErrNoFactory = errors.New("no disk factory")

	// ErrUnknownDisk is the error wrapped by the error returned from the
	// creator when the disk factory has no disk of the id.
	ErrUnknownDisk = errors.New("unknown disk")

	// ErrDisk is the error wrapped, along with the error of the disk
	// factory, by the error of a check when the disk cannot be taken.
	ErrDisk = errors.New("unable to get disk")

	// ErrStat is the error wrapped, along with the error of the disk, by
	// the error of a check when the path cannot be stated, such as when
	// it does not exist or the backend does not answer.
	ErrStat = errors.New("unable to stat disk path")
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

// newErrUnknownDisk returns the error wrapping ErrUnknownDisk with the
// message and the ErrorFieldID and ErrorFieldDisk context fields.
func newErrUnknownDisk(
	message string,
	id string,
	disk string,
) *flam.Error {
	return flam.NewWrappedError(ErrUnknownDisk, message).
		With(ErrorFieldID, id).
		With(ErrorFieldDisk, disk)
}

// newErrDisk returns the error wrapping ErrDisk, joined with the cause,
// with the message and the ErrorFieldID and ErrorFieldDisk context fields.
func newErrDisk(
	message string,
	id string,
	disk string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrDisk, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldDisk, disk)
}

// newErrStat returns the error wrapping ErrStat, joined with the cause,
// with the message and the ErrorFieldID, ErrorFieldDisk and ErrorFieldPath
// context fields.
func newErrStat(
	message string,
	id string,
	disk string,
	path string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrStat, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldDisk, disk).
		With(ErrorFieldPath, path)
}
