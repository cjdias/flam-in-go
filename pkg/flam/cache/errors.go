package cache

import (
	"errors"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// The errors wrapped by the errors of the drivers when caching an object
// fails, whatever the driver, so that the callers of an adaptor can tell
// them apart.
var (
	// ErrKey is the error wrapped by the error of a key generator, and so
	// of an adaptor, when the key of an object cannot be generated.
	ErrKey = errors.New("unable to generate cache key")

	// ErrSerialize is the error wrapped by the error of a serializer, and
	// so of an adaptor, when an object cannot be serialized.
	ErrSerialize = errors.New("unable to serialize cache value")

	// ErrDeserialize is the error wrapped by the error of a serializer,
	// and so of an adaptor, when a cached value cannot be deserialized
	// into an object.
	ErrDeserialize = errors.New("unable to deserialize cache value")

	// ErrStorage is the error wrapped, along with the error of the store,
	// by the error of an adaptor when its store fails.
	ErrStorage = errors.New("cache storage failure")
)

// The errors of the [Loader].
var (
	// ErrNotFound is the error the load function of a [Loader] returns,
	// wrapped or as is, when the object it loads does not exist, so that
	// the loader can remember it, with [WithNegativeTTL], and its callers
	// can tell it apart.
	ErrNotFound = errors.New("cache object not found")

	// ErrNilAdaptor and ErrNilLoad are the errors wrapped by the error
	// returned from [NewLoader] when the adaptor or the load function is
	// nil.
	ErrNilAdaptor = errors.New("nil cache loader adaptor")
	ErrNilLoad    = errors.New("nil cache loader load function")

	// ErrNotKeyed is the error wrapped by the error returned from
	// [NewLoader] when the adaptor does not tell the keys of its objects,
	// as a [flam.ICacheKeyedAdaptor] does, and no [WithKeyGenerator]
	// option gives a key generator.
	ErrNotKeyed = errors.New("cache loader adaptor tells no keys")

	// ErrInvalidOption is the error wrapped by the error returned from
	// [NewLoader] when an option holds an invalid value.
	ErrInvalidOption = errors.New("invalid cache loader option")

	// ErrNilObject is the error wrapped by the error returned from
	// [Loader.Get] when the object is nil.
	ErrNilObject = errors.New("nil cache loader object")

	// ErrLoadPanic is the error wrapped by the error returned from
	// [Loader.Get] when the load function panicked.
	ErrLoadPanic = errors.New("cache loader load function panicked")
)

// newErrNilAdaptor returns the error wrapping ErrNilAdaptor with the
// message.
func newErrNilAdaptor(
	message string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilAdaptor, message)
}

// newErrNilLoad returns the error wrapping ErrNilLoad with the message and
// the ErrorFieldID context field of the adaptor.
func newErrNilLoad(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilLoad, message).
		With(ErrorFieldID, id)
}

// newErrNotKeyed returns the error wrapping ErrNotKeyed with the message
// and the ErrorFieldID context field of the adaptor.
func newErrNotKeyed(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrNotKeyed, message).
		With(ErrorFieldID, id)
}

// newErrNilObject returns the error wrapping ErrNilObject with the message
// and the ErrorFieldID context field of the adaptor.
func newErrNilObject(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilObject, message).
		With(ErrorFieldID, id)
}

// newErrNotFound returns the error wrapping ErrNotFound with the message,
// the ErrorFieldID context field of the adaptor and the ErrorFieldKey one.
func newErrNotFound(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(ErrNotFound, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key)
}

// newErrLoadPanic returns the error wrapping ErrLoadPanic with the
// message, the ErrorFieldID context field of the adaptor, the
// ErrorFieldKey one and the ErrorFieldPanic one of the recovered value.
func newErrLoadPanic(
	message string,
	id string,
	key string,
	recovered any,
) *flam.Error {
	return flam.NewWrappedError(ErrLoadPanic, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key).
		With(ErrorFieldPanic, recovered)
}

// newErrInvalidOption returns the error wrapping ErrInvalidOption with
// the ErrorFieldID context field of the adaptor and the ErrorFieldOption
// one.
func newErrInvalidOption(
	id string,
	option string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidOption, loaderNewMessage).
		With(ErrorFieldID, id).
		With(ErrorFieldOption, option)
}

// newErrWrapped returns the error wrapping err with the message, the
// ErrorFieldID context field of the adaptor, and the ErrorFieldKey one
// when the key is known: the error of the key function, or of the done
// context.
func newErrWrapped(
	message string,
	id string,
	key string,
	err error,
) *flam.Error {
	e := flam.NewWrappedError(err, message).
		With(ErrorFieldID, id)
	if key != "" {
		e = e.With(ErrorFieldKey, key)
	}
	return e
}
