package translator

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrNilLocale is the error wrapped by the error returned from
	// [NewTranslator] when the locale is nil.
	ErrNilLocale = errors.New("nil translator locale")

	// ErrInvalidKey is the error wrapped by the error returned from a
	// translator when a key cannot be compared, such as a slice, and so
	// cannot identify a text.
	ErrInvalidKey = errors.New("invalid translation key")

	// ErrMissingPlural is the error wrapped by the error returned from the
	// C, O and R methods of a translator when the key has plural texts,
	// but none for the plural rule of the number, as VerifyTranslations
	// reports.
	ErrMissingPlural = errors.New("missing plural translation")

	// ErrInvalidField is the error wrapped by the error returned from a
	// translator creator when the [ConfigFieldTranslations] field is not
	// a bag.
	ErrInvalidField = errors.New("invalid translator field")

	// ErrTranslation is the error wrapped, along with its cause, by the
	// error returned from a translator creator when a text of the
	// [ConfigFieldTranslations] field is invalid, or is rejected by the
	// translator, such as a plural text missing a plural rule of the
	// locale.
	ErrTranslation = errors.New("invalid translation")
)

// newErrNilLocale returns the error wrapping ErrNilLocale with the
// message and the ErrorFieldID context field.
func newErrNilLocale(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilLocale, message).
		With(ErrorFieldID, id)
}

// newErrInvalidKey returns the error wrapping ErrInvalidKey with the
// message and the ErrorFieldID, ErrorFieldLocale and ErrorFieldKey context
// fields.
func newErrInvalidKey(
	message string,
	id string,
	locale string,
	key any,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidKey, message).
		With(ErrorFieldID, id).
		With(ErrorFieldLocale, locale).
		With(ErrorFieldKey, fmt.Sprintf("%v", key))
}

// newErrMissingPlural returns the error wrapping ErrMissingPlural with the
// message and the ErrorFieldID, ErrorFieldLocale and ErrorFieldKey context
// fields.
func newErrMissingPlural(
	message string,
	id string,
	locale string,
	key any,
) *flam.Error {
	return flam.NewWrappedError(ErrMissingPlural, message).
		With(ErrorFieldID, id).
		With(ErrorFieldLocale, locale).
		With(ErrorFieldKey, fmt.Sprintf("%v", key))
}
