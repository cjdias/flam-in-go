package file

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the stream configuration, or its default,
	// does not hold a value of the expected type: a level, a list of
	// non-empty channels, non-empty serializer and disk ids and path, and
	// a mode of permission bits.
	ErrInvalidField = errors.New("invalid file log stream field")

	// ErrSerializer is the error wrapped, along with the error of the
	// [flam.ILogSerializerFactory], by the error returned from the creator
	// when the serializer cannot be taken from the factory.
	ErrSerializer = errors.New("unable to get file log stream serializer")

	// ErrDisk is the error wrapped, along with the error of the
	// [flam.IDiskFactory], or ErrMissingFactory, by the error returned
	// from the creator when the disk cannot be taken from the factory.
	ErrDisk = errors.New("unable to get file log stream disk")

	// ErrMissingFactory is the error wrapped, along with ErrDisk, by the
	// error returned from the creator when the container provides no
	// [flam.IDiskFactory].
	ErrMissingFactory = errors.New("factory not provided by the container")

	// ErrOpen is the error wrapped, along with the error of the disk, by
	// the error returned from the creator when the file cannot be opened.
	ErrOpen = errors.New("unable to open log file")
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

// newErrSerializer returns the error wrapping ErrSerializer, joined with
// the error of the factory, with the message and the ErrorFieldID and
// ErrorFieldSerializer context fields.
func newErrSerializer(
	message string,
	id string,
	serializer string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrSerializer, err), message).
		With(ErrorFieldID, id).
		With(ErrorFieldSerializer, serializer)
}

// newErrDisk returns the error wrapping ErrDisk, joined with the error of
// the factory or with ErrMissingFactory, with the message and the
// ErrorFieldID and ErrorFieldDisk context fields.
func newErrDisk(
	message string,
	id string,
	disk string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrDisk, err), message).
		With(ErrorFieldID, id).
		With(ErrorFieldDisk, disk)
}

// newErrOpen returns the error wrapping ErrOpen, joined with the error of
// the disk, with the message and the ErrorFieldID, ErrorFieldDisk and
// ErrorFieldPath context fields.
func newErrOpen(
	message string,
	id string,
	disk string,
	path string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrOpen, err), message).
		With(ErrorFieldID, id).
		With(ErrorFieldDisk, disk).
		With(ErrorFieldPath, path)
}
