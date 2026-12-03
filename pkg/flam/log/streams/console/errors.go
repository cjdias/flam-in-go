package console

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the stream configuration, or its default,
	// does not hold a value of the expected type: a level, a list of
	// non-empty channels, a non-empty serializer id, and an output among
	// OutputStdout and OutputStderr.
	ErrInvalidField = errors.New("invalid console log stream field")

	// ErrSerializer is the error wrapped, along with the error of the
	// [flam.ILogSerializerFactory], by the error returned from the creator
	// when the serializer cannot be taken from the factory.
	ErrSerializer = errors.New("unable to get console log stream serializer")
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
