package base

import (
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/translator"
)

// newErrInvalidField returns the error wrapping translator.ErrInvalidField
// with the message and the translator.ErrorFieldID,
// translator.ErrorFieldLocale and translator.ErrorFieldField context
// fields, the latter holding translator.ConfigFieldTranslations.
func newErrInvalidField(
	message string,
	id string,
	locale string,
) *flam.Error {
	return flam.NewWrappedError(translator.ErrInvalidField, message).
		With(translator.ErrorFieldID, id).
		With(translator.ErrorFieldLocale, locale).
		With(translator.ErrorFieldField, translator.ConfigFieldTranslations)
}

// newErrTranslation returns the error wrapping translator.ErrTranslation,
// joined with the cause, with the message and the translator.ErrorFieldID
// and translator.ErrorFieldLocale context fields, and the
// translator.ErrorFieldKey one when the key is not empty.
func newErrTranslation(
	message string,
	id string,
	locale string,
	key string,
	cause error,
) *flam.Error {
	e := flam.NewWrappedError(fmt.Errorf("%w: %w", translator.ErrTranslation, cause), message).
		With(translator.ErrorFieldID, id).
		With(translator.ErrorFieldLocale, locale)
	if key != "" {
		e = e.With(translator.ErrorFieldKey, key)
	}
	return e
}
