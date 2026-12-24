// Command serializers shows the cache serializers of flam: how a cache
// adaptor turns its objects into strings and back. It covers the default
// JSON serializer, caching the exported fields only, a serializer driver
// of the program (encoding/gob here), provided to the serializer factory
// along with the flam one, adaptors choosing their serializer, and the
// errors of objects that cannot be encoded or decoded.
//
// Run it from the root of the repository:
//
//	go run ./examples/cache/serializers
//
// It needs no external service: the serializers are used directly, and
// through memory adaptors.
package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/gob"
	"errors"
	"fmt"
	"log"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/cache"
	"github.com/cjdias/flam-in-go/pkg/flam/cache/adaptors/memory"
	"github.com/cjdias/flam-in-go/pkg/flam/cache/key_generators/field"
	"github.com/cjdias/flam-in-go/pkg/flam/cache/serializers/json"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// account is the cached object. Its unexported field is not cached by the
// JSON nor the gob serializer, both encoding the exported fields only.
type account struct {
	Id      int
	Owner   string
	Balance int64
	session string // never cached
}

// broken is an object JSON cannot encode, as it holds a channel.
type broken struct {
	Id      int
	Updates chan int
}

// gobDriver is the driver name of the serializers of the program, held by
// the driver field of their configuration.
const gobDriver = "example.cache.serializers.driver.gob"

// gobSerializer is a serializer of the program, encoding the objects with
// encoding/gob, written in base64 as the values of a cache are strings. A
// serializer is a flam.ICacheSerializer: a resource, telling its id, that
// serializes an object and deserializes a string into a pointer.
type gobSerializer struct {
	id string
}

// compile time check that gobSerializer implements ICacheSerializer
var _ flam.ICacheSerializer = gobSerializer{}

// Id returns the id of the serializer in its factory.
func (s gobSerializer) Id() string {
	return s.id
}

// Serialize returns the base64 text of the gob encoding of the object,
// failing with an error wrapping cache.ErrSerialize, as the serializers of
// flam do, so that the callers tell the failure apart.
func (s gobSerializer) Serialize(obj any) (string, error) {
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(obj); err != nil {
		return "", fmt.Errorf("%w: %w", cache.ErrSerialize, err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// Deserialize decodes the text into the object, a non-nil pointer,
// failing with an error wrapping cache.ErrDeserialize.
func (s gobSerializer) Deserialize(data string, obj any) error {
	raw, err := base64.StdEncoding.DecodeString(data)
	if err == nil {
		err = gob.NewDecoder(bytes.NewReader(raw)).Decode(obj)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", cache.ErrDeserialize, err)
	}
	return nil
}

// gobCreator creates the serializers of the gobDriver driver, for the
// serializer factory.
type gobCreator struct{}

// compile time check that gobCreator implements ICacheSerializerCreator
var _ flam.ICacheSerializerCreator = gobCreator{}

// Accept accepts the configurations of the gobDriver driver.
func (gobCreator) Accept(bag flam.IBag) bool {
	return bag.String(factory.ConfigFieldDriver) == gobDriver
}

// Create returns the serializer of the id the factory gives in the
// factory.ConfigFieldId field.
func (gobCreator) Create(bag flam.IBag) (flam.ICacheSerializer, error) {
	return gobSerializer{id: bag.String(factory.ConfigFieldId)}, nil
}

// gobBundle provides the gobCreator in the cache.SerializerCreatorGroup
// container group, where the serializer factory collects its creators.
type gobBundle struct{}

// Id returns the id of the bundle.
func (gobBundle) Id() string {
	return "example.cache.serializers.gob"
}

// Register provides the creator in the group of the serializer creators.
func (gobBundle) Register(a flam.IApp) error {
	return a.Provide(func() flam.ICacheSerializerCreator { return gobCreator{} },
		dig.Group(cache.SerializerCreatorGroup))
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the whole example, so that its deferred cleanups run before
// main exits, even when a step fails.
func run() error {
	// The equivalent YAML of the configuration is:
	//
	//	flam:
	//	  cache:
	//	    serializers:
	//	      # json, the default one, configured by the json bundle
	//	      gob: {driver: example.cache.serializers.driver.gob}
	//	    adaptors:
	//	      as_json: {driver: flam.cache.adaptors.driver.memory}
	//	      as_gob:  {driver: flam.cache.adaptors.driver.memory, serializer: gob}
	values := container.Bag{}
	for path, value := range map[string]any{
		cache.SerializerConfigPath + ".gob": container.Bag{
			factory.ConfigFieldDriver: gobDriver,
		},
		// this adaptor takes the default serializer, the one at
		// cache.DefaultSerializerConfigPath, set to "json" by the json
		// bundle
		cache.AdaptorConfigPath + ".as_json": container.Bag{
			factory.ConfigFieldDriver: memory.Driver,
		},
		// cache.ConfigFieldSerializer names the serializer of an adaptor
		cache.AdaptorConfigPath + ".as_gob": container.Bag{
			factory.ConfigFieldDriver:   memory.Driver,
			cache.ConfigFieldSerializer: "gob",
		},
	} {
		if err := values.Set(path, value); err != nil {
			return err
		}
	}

	a := app.New(values)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	fmt.Println("1. Register the cache bundles and the serializer of the program")
	for _, b := range []flam.IBundle{
		cache.NewBundle(), json.NewBundle(), field.NewBundle(), memory.NewBundle(), gobBundle{},
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	return a.Invoke(func(serializers flam.ICacheSerializerFactory, adaptors flam.ICacheAdaptorFactory) error {
		ctx := context.Background()
		fmt.Println("   serializers:", serializers.Available())
		acc := &account{Id: 1, Owner: "ann", Balance: 1500, session: "secret"}

		// The serializers can be used directly, as the adaptors do.
		fmt.Println("2. The text of each serializer")
		for _, id := range []string{json.Id, "gob"} {
			s, err := serializers.Get(id)
			if err != nil {
				return err
			}
			text, err := s.Serialize(acc)
			if err != nil {
				return err
			}
			back := &account{}
			if err := s.Deserialize(text, back); err != nil {
				return err
			}
			fmt.Printf("   %-4s %s\n        decoded %+v (session not cached)\n", id, text, *back)
		}

		// Each adaptor encodes with its own serializer, transparently to
		// its callers: the same calls work on both.
		fmt.Println("3. Adaptors of different serializers")
		for _, id := range []string{"as_json", "as_gob"} {
			adaptor, err := adaptors.Get(id)
			if err != nil {
				return err
			}
			if err := adaptor.Set(ctx, acc); err != nil {
				return err
			}
			got := &account{Id: 1}
			if _, err := adaptor.Get(ctx, got); err != nil {
				return err
			}
			fmt.Printf("   %-7s Get(1) = %+v\n", id, *got)
		}

		// An object the serializer cannot encode fails the write with an
		// error wrapping cache.ErrSerialize; a text it cannot decode
		// fails with cache.ErrDeserialize.
		fmt.Println("4. Errors")
		asJSON, err := adaptors.Get("as_json")
		if err != nil {
			return err
		}
		if err := asJSON.Set(ctx, &broken{Id: 2, Updates: make(chan int)}); errors.Is(err, cache.ErrSerialize) {
			fmt.Println("   Set of a channel field:", err)
		}
		gobs, err := serializers.Get("gob")
		if err != nil {
			return err
		}
		if err := gobs.Deserialize("%%%", &account{}); errors.Is(err, cache.ErrDeserialize) {
			fmt.Println("   Deserialize of garbage:", err)
		}
		return nil
	})
}
