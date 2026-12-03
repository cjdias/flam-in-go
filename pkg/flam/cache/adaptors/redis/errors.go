package redis

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/cache"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the adaptor configuration, or its default,
	// does not hold a non-empty id.
	ErrInvalidField = errors.New("invalid redis cache adaptor field")

	// ErrSerializer is the error wrapped, along with the error of the
	// [flam.ICacheSerializerFactory], by the error returned from the
	// creator when the serializer cannot be taken from the factory.
	ErrSerializer = errors.New("unable to get redis cache adaptor serializer")

	// ErrKeyGenerator is the error wrapped, along with the error of the
	// [flam.ICacheKeyGeneratorFactory], by the error returned from the
	// creator when the key generator cannot be taken from the factory.
	ErrKeyGenerator = errors.New("unable to get redis cache adaptor key generator")

	// ErrConnection is the error wrapped, along with the error of the
	// [flam.IRedisConnectionFactory], by the error returned from the
	// creator when the connection cannot be taken from the factory, or
	// when no bundle provides the factory.
	ErrConnection = errors.New("unable to get redis cache adaptor connection")

	// ErrNilKeyGenerator, ErrNilSerializer and ErrNilConnection are the
	// errors wrapped by the error returned from [NewAdaptor] when the
	// key generator, the serializer or the connection is nil.
	ErrNilKeyGenerator = errors.New("nil redis cache adaptor key generator")
	ErrNilSerializer   = errors.New("nil redis cache adaptor serializer")
	ErrNilConnection   = errors.New("nil redis cache adaptor connection")

	// ErrInvalidTTL is the error wrapped by the error returned from
	// SetEphemeral when the ttl is not positive.
	ErrInvalidTTL = errors.New("invalid redis cache adaptor ttl")
)

// errNoConnections is the cause of the ErrConnection errors when no
// bundle provides the redis connection factory.
var errNoConnections = errors.New("no redis connection factory")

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
// the cause, the error of the serializer factory, with the message and the
// ErrorFieldID and ErrorFieldSerializer context fields.
func newErrSerializer(
	message string,
	id string,
	serializerID string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrSerializer, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldSerializer, serializerID)
}

// newErrKeyGenerator returns the error wrapping ErrKeyGenerator, joined
// with the cause, the error of the key generator factory, with the message
// and the ErrorFieldID and ErrorFieldKeyGenerator context fields.
func newErrKeyGenerator(
	message string,
	id string,
	keyGeneratorID string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrKeyGenerator, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldKeyGenerator, keyGeneratorID)
}

// newErrConnection returns the error wrapping ErrConnection, joined with
// the cause, the error of the connection factory, with the message and the
// ErrorFieldID and ErrorFieldConnection context fields.
func newErrConnection(
	message string,
	id string,
	connectionID string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrConnection, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldConnection, connectionID)
}

// newErrNilKeyGenerator returns the error wrapping ErrNilKeyGenerator with
// the message and the ErrorFieldID context field.
func newErrNilKeyGenerator(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilKeyGenerator, message).
		With(ErrorFieldID, id)
}

// newErrNilSerializer returns the error wrapping ErrNilSerializer with the
// message and the ErrorFieldID context field.
func newErrNilSerializer(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilSerializer, message).
		With(ErrorFieldID, id)
}

// newErrNilConnection returns the error wrapping ErrNilConnection with the
// message and the ErrorFieldID context field.
func newErrNilConnection(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilConnection, message).
		With(ErrorFieldID, id)
}

// newErrInvalidTTL returns the error wrapping ErrInvalidTTL with the
// message and the ErrorFieldID context field.
func newErrInvalidTTL(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidTTL, message).
		With(ErrorFieldID, id)
}

// newErrStorage returns the error wrapping cache.ErrStorage, joined with
// the error of the connection, with the message and the ErrorFieldID
// context field.
func newErrStorage(
	message string,
	id string,
	err error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", cache.ErrStorage, err), message).
		With(ErrorFieldID, id)
}

// newErrObject returns the error wrapping the error of the key generator
// or the serializer for an object, with the message and the ErrorFieldID
// context field, and the cache.ErrorFieldKey one when the key is known.
func newErrObject(
	message string,
	id string,
	key string,
	err error,
) *flam.Error {
	e := flam.NewWrappedError(err, message).
		With(ErrorFieldID, id)
	if key != "" {
		e = e.With(cache.ErrorFieldKey, key)
	}
	return e
}
