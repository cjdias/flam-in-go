package json

import (
	"encoding/json"
	"errors"
	"reflect"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// serializer is the [flam.ICacheSerializer] of the JSON encoding.
type serializer struct {
	id string
}

// compile time check that *serializer implements ICacheSerializer
var _ flam.ICacheSerializer = (*serializer)(nil)

func (s *serializer) Id() string {
	return s.id
}

// Serialize returns the JSON encoding of the object, failing with
// cache.ErrSerialize when it cannot be encoded.
func (s *serializer) Serialize(
	obj any,
) (string, error) {
	data, err := json.Marshal(obj)
	if err != nil {
		return "", newErrSerialize(serializerSerializeMessage, s.id, obj, err)
	}
	return string(data), nil
}

// Deserialize decodes the JSON encoding into the object, failing with
// cache.ErrDeserialize when it is not a non-nil pointer or the data does
// not decode into it.
func (s *serializer) Deserialize(
	data string,
	obj any,
) error {
	if rv := reflect.ValueOf(obj); rv.Kind() != reflect.Pointer || rv.IsNil() {
		return newErrDeserialize(serializerDeserializeMessage, s.id, obj, errNotPointer)
	}
	if err := json.Unmarshal([]byte(data), obj); err != nil {
		return newErrDeserialize(serializerDeserializeMessage, s.id, obj, err)
	}
	return nil
}

// Messages of the errors returned by the serializer.
const (
	serializerSerializeMessage   = "unable to serialize json cache value"
	serializerDeserializeMessage = "unable to deserialize json cache value"
)

// errNotPointer is the cause of the errors of the objects Deserialize
// cannot decode into.
var errNotPointer = errors.New("not a non-nil pointer")
