package json

import (
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/cache"
)

// newErrSerialize returns the error wrapping cache.ErrSerialize, joined
// with the cause, with the message and the cache.ErrorFieldID and
// cache.ErrorFieldType context fields.
func newErrSerialize(
	message string,
	id string,
	obj any,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", cache.ErrSerialize, cause), message).
		With(cache.ErrorFieldID, id).
		With(cache.ErrorFieldType, fmt.Sprintf("%T", obj))
}

// newErrDeserialize returns the error wrapping cache.ErrDeserialize,
// joined with the cause, with the message and the cache.ErrorFieldID and
// cache.ErrorFieldType context fields.
func newErrDeserialize(
	message string,
	id string,
	obj any,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", cache.ErrDeserialize, cause), message).
		With(cache.ErrorFieldID, id).
		With(cache.ErrorFieldType, fmt.Sprintf("%T", obj))
}
