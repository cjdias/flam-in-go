package standard

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/validator"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when the parser field of the validator configuration, or its
	// default, does not hold a non-empty id, or the converter field a
	// string.
	ErrInvalidField = errors.New("invalid standard validator field")

	// ErrParser is the error wrapped, along with the error of the
	// [flam.IValidationParserFactory], by the error returned from the
	// creator when the parser cannot be taken from the factory.
	ErrParser = errors.New("unable to get standard validator parser")

	// ErrConverter is the error wrapped, along with the error of the
	// [flam.IValidationErrorConverterFactory], by the error returned from
	// the creator when the converter cannot be taken from the factory.
	ErrConverter = errors.New("unable to get standard validator converter")

	// ErrNilParser is the error wrapped by the error returned from
	// [NewValidator] when the parser is nil.
	ErrNilParser = errors.New("nil standard validator parser")

	// ErrRegister is the error wrapped, along with the error of the
	// parser, by the error returned from [NewValidator] when the parser
	// fails to register its messages.
	ErrRegister = errors.New("unable to register standard validator parser")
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

// newErrParser returns the error wrapping ErrParser, joined with the cause,
// the error of the parser factory, with the message and the ErrorFieldID
// and ErrorFieldParser context fields.
func newErrParser(
	message string,
	id string,
	parserID string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrParser, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldParser, parserID)
}

// newErrConverter returns the error wrapping ErrConverter, joined with the
// cause, the error of the converter factory, with the message and the
// ErrorFieldID and ErrorFieldConverter context fields.
func newErrConverter(
	message string,
	id string,
	converterID string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrConverter, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldConverter, converterID)
}

// newErrNilParser returns the error wrapping ErrNilParser with the message
// and the ErrorFieldID context field.
func newErrNilParser(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilParser, message).
		With(ErrorFieldID, id)
}

// newErrRegister returns the error wrapping ErrRegister, joined with the
// cause, the error of the parser, with the message and the ErrorFieldID
// context field.
func newErrRegister(
	message string,
	id string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRegister, cause), message).
		With(ErrorFieldID, id)
}

// newErrInvalidValue returns the error wrapping validator.ErrInvalidValue,
// joined with the error of go-playground, with the message and the
// validator.ErrorFieldID and validator.ErrorFieldType context fields.
func newErrInvalidValue(
	message string,
	id string,
	value any,
	err error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", validator.ErrInvalidValue, err), message).
		With(validator.ErrorFieldID, id).
		With(validator.ErrorFieldType, fmt.Sprintf("%T", value))
}
