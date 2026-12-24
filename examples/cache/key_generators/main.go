// Command key_generators shows the cache key generators of flam: the keys
// a cache adaptor stores its objects under. It covers the default field
// key generator, its field, prefix and type options, the field values it
// accepts (strings, integers, fmt.Stringer and encoding.TextMarshaler
// values, promoted fields of embedded structs such as flam.Record), its
// errors, and a key generator driver of the program, provided to the key
// generator factory along with the flam ones.
//
// Run it from the root of the repository:
//
//	go run ./examples/cache/key_generators
//
// It needs no external service: the key generators are used directly, and
// through a memory adaptor.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"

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

// user embeds flam.Record, whose Id field is promoted: the default field
// key generator, keying by "Id", keys it as any struct of an Id field.
type user struct {
	flam.Record

	Email string
}

// sku is a product code formatted by its String method, as the field key
// generator formats a field of a fmt.Stringer type.
type sku struct {
	family string
	number int
}

// String returns the text of the code, such as "LMP-0007".
func (s sku) String() string {
	return fmt.Sprintf("%s-%04d", strings.ToUpper(s.family), s.number)
}

// product is keyed by its Code field, a sku.
type product struct {
	Code sku
	Name string
}

// hashDriver is the driver name of the key generators of the program,
// held by the driver field of their configuration.
const hashDriver = "example.cache.key_generators.driver.hash"

// hashGenerator is a key generator of the program: it keys an object by
// the SHA-256 hash of its fmt %v text, such as for objects of no single
// identity field. A key generator is a flam.ICacheKeyGenerator: a
// resource, telling its id, that generates the key of an object.
type hashGenerator struct {
	id     string
	prefix string
}

// compile time check that hashGenerator implements ICacheKeyGenerator
var _ flam.ICacheKeyGenerator = hashGenerator{}

// Id returns the id of the key generator in its factory.
func (g hashGenerator) Id() string {
	return g.id
}

// Generate returns the prefix followed by the first 16 hexadecimal digits
// of the hash of the object.
func (g hashGenerator) Generate(obj any) (string, error) {
	if obj == nil {
		return "", fmt.Errorf("%w: nil object", cache.ErrKey)
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%v", obj))
	return g.prefix + hex.EncodeToString(sum[:8]), nil
}

// hashCreator creates the key generators of the hashDriver driver, for
// the key generator factory. A factory asks its creators, in turn, whether
// they Accept a configuration, then has the first accepting it Create the
// resource.
type hashCreator struct{}

// compile time check that hashCreator implements ICacheKeyGeneratorCreator
var _ flam.ICacheKeyGeneratorCreator = hashCreator{}

// Accept accepts the configurations of the hashDriver driver.
func (hashCreator) Accept(bag flam.IBag) bool {
	return bag.String(factory.ConfigFieldDriver) == hashDriver
}

// Create returns the key generator of the configuration, whose id the
// factory sets in its factory.ConfigFieldId field, and whose prefix is
// read from its "prefix" field.
func (hashCreator) Create(bag flam.IBag) (flam.ICacheKeyGenerator, error) {
	return hashGenerator{id: bag.String(factory.ConfigFieldId), prefix: bag.String("prefix")}, nil
}

// hashBundle provides the hashCreator in the cache.KeyGeneratorCreatorGroup
// container group, where the key generator factory collects its creators:
// the program extends the cache feature as the flam drivers do.
type hashBundle struct{}

// Id returns the id of the bundle.
func (hashBundle) Id() string {
	return "example.cache.key_generators.hash"
}

// Register provides the creator in the group of the key generator
// creators.
func (hashBundle) Register(a flam.IApp) error {
	return a.Provide(func() flam.ICacheKeyGeneratorCreator { return hashCreator{} },
		dig.Group(cache.KeyGeneratorCreatorGroup))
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
	//	    key_generators:
	//	      # field, the default one, configured by the field bundle
	//	      prefixed: {driver: flam.cache.key_generators.driver.field, prefix: "app:"}
	//	      untyped:  {driver: flam.cache.key_generators.driver.field, type: false}
	//	      by_code:  {driver: flam.cache.key_generators.driver.field, field: Code, type: false, prefix: "sku:"}
	//	      hashed:   {driver: example.cache.key_generators.driver.hash, prefix: "h:"}
	//	    adaptors:
	//	      products: {driver: flam.cache.adaptors.driver.memory, key_generator: by_code}
	values := container.Bag{}
	for path, value := range map[string]any{
		// field.ConfigFieldPrefix puts a prefix before every key
		cache.KeyGeneratorConfigPath + ".prefixed": container.Bag{
			factory.ConfigFieldDriver: field.Driver,
			field.ConfigFieldPrefix:   "app:",
		},
		// field.ConfigFieldType false leaves the type out of the keys:
		// objects of different types and equal ids then share a key
		cache.KeyGeneratorConfigPath + ".untyped": container.Bag{
			factory.ConfigFieldDriver: field.Driver,
			field.ConfigFieldType:     false,
		},
		// field.ConfigFieldField names the struct field of the key
		cache.KeyGeneratorConfigPath + ".by_code": container.Bag{
			factory.ConfigFieldDriver: field.Driver,
			field.ConfigFieldField:    "Code",
			field.ConfigFieldType:     false,
			field.ConfigFieldPrefix:   "sku:",
		},
		// a key generator of the driver of the program
		cache.KeyGeneratorConfigPath + ".hashed": container.Bag{
			factory.ConfigFieldDriver: hashDriver,
			"prefix":                  "h:",
		},
		// an adaptor naming its key generator, rather than taking the
		// default one
		cache.AdaptorConfigPath + ".products": container.Bag{
			factory.ConfigFieldDriver:     memory.Driver,
			cache.ConfigFieldKeyGenerator: "by_code",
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

	fmt.Println("1. Register the cache bundles and the key generator of the program")
	for _, b := range []flam.IBundle{
		cache.NewBundle(), json.NewBundle(), field.NewBundle(), memory.NewBundle(), hashBundle{},
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	return a.Invoke(func(generators flam.ICacheKeyGeneratorFactory, adaptors flam.ICacheAdaptorFactory) error {
		fmt.Println("   key generators:", generators.Available())

		// keyOf prints the key the generator of the id gives the object,
		// or its error.
		keyOf := func(id string, obj any) {
			g, err := generators.Get(id)
			if err != nil {
				fmt.Printf("   %-8s -> %v\n", id, err)
				return
			}
			key, err := g.Generate(obj)
			if err != nil {
				fmt.Printf("   %-8s %T -> error: %v\n", id, obj, err)
				return
			}
			fmt.Printf("   %-8s %T -> %q\n", id, obj, key)
		}

		ann := &user{Record: flam.Record{Id: 7}, Email: "ann@example.com"}
		lamp := &product{Code: sku{family: "lmp", number: 7}, Name: "lamp"}

		// The field key generator of id field.Id ("field"), configured
		// by the field bundle, keys by the package and name of the type
		// then the Id field.
		fmt.Println("2. The default field key generator")
		keyOf(field.Id, ann)

		fmt.Println("3. Its options")
		keyOf("prefixed", ann)
		keyOf("untyped", ann)
		// the Code field is a sku, formatted by its String method
		keyOf("by_code", lamp)

		fmt.Println("4. The key generator of the program")
		keyOf("hashed", lamp)

		// An adaptor uses the keys of its key generator: Keys tells them.
		fmt.Println("5. An adaptor stores the objects under the keys of its generator")
		products, err := adaptors.Get("products")
		if err != nil {
			return err
		}
		if err := products.Set(context.Background(), lamp); err != nil {
			return err
		}
		keys, err := products.(flam.ICacheKeyedAdaptor).Keys(lamp)
		if err != nil {
			return err
		}
		fmt.Println("   products stores the lamp under", keys)
		other := &product{Code: sku{family: "lmp", number: 7}}
		if _, err := products.Get(context.Background(), other); err != nil {
			return err
		}
		fmt.Println("   an object holding only its code reads", other.Name)

		// The field key generator fails with cache.ErrKey for the objects
		// it cannot key.
		fmt.Println("6. Errors")
		keyOf(field.Id, &struct{ Id int }{Id: 1}) // unnamed type, while typed
		keyOf(field.Id, &product{})               // no Id field
		keyOf(field.Id, "not a struct")
		g, _ := generators.Get(field.Id)
		if _, err := g.Generate(nil); errors.Is(err, cache.ErrKey) {
			fmt.Println("   a nil object fails with cache.ErrKey")
		}
		// a key generator of no configuration is unknown to the factory
		keyOf("nope", ann)
		return nil
	})
}
