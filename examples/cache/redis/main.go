// Command redis shows the cache feature of flam with the redis adaptor,
// which caches objects in a Redis server, shared by every process using
// it: wiring an adaptor to a redis connection, the keys and values it
// writes in the server, ephemeral values expiring with the Redis TTL, two
// adaptors kept apart in one server by the prefixes of their key
// generators, and the errors of a value that cannot be decoded and of a
// missing connection.
//
// Run it from the root of the repository:
//
//	go run ./examples/cache/redis
//
// It needs no external service: the redis connection uses the mini
// driver, an in-memory Redis server of the process. Replacing its driver
// by the standard one, with a host and a port, caches in a real server,
// as examples/redis/standard shows.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/cache"
	"github.com/cjdias/flam-in-go/pkg/flam/cache/adaptors/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/cache/key_generators/field"
	"github.com/cjdias/flam-in-go/pkg/flam/cache/serializers/json"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	flamredis "github.com/cjdias/flam-in-go/pkg/flam/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections/mini"
)

// product is a cached object, keyed by its Id field.
type product struct {
	Id    int
	Name  string
	Price float64
}

// session is another cached object, keyed by its Token field, stored in
// the same Redis server under keys of another prefix.
type session struct {
	Token  string
	UserId int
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
	//	  redis:
	//	    connections:
	//	      cache: {driver: flam.redis.connections.driver.mini}
	//	  cache:
	//	    key_generators:
	//	      products: {driver: flam.cache.key_generators.driver.field, prefix: "shop:", type: false}
	//	      sessions: {driver: flam.cache.key_generators.driver.field, prefix: "session:", type: false, field: Token}
	//	    adaptors:
	//	      products: {driver: flam.cache.adaptors.driver.redis, connection: cache, key_generator: products}
	//	      sessions: {driver: flam.cache.adaptors.driver.redis, connection: cache, key_generator: sessions}
	//	      orphan:   {driver: flam.cache.adaptors.driver.redis, connection: nope}
	values := container.Bag{}
	for path, value := range map[string]any{
		// the redis connection the adaptors cache in
		flamredis.ConnectionConfigPath + ".cache": container.Bag{
			factory.ConfigFieldDriver: mini.Driver,
		},
		// The adaptors of one server share its keys: each adaptor here
		// has a key generator of its own prefix, so that their keys never
		// collide. Giving their connections different databases would
		// keep them apart too.
		cache.KeyGeneratorConfigPath + ".products": container.Bag{
			factory.ConfigFieldDriver: field.Driver,
			field.ConfigFieldPrefix:   "shop:",
			// the type of the objects is left out of the keys, so that
			// they read "shop:7" rather than "shop:main.product:7"
			field.ConfigFieldType: false,
		},
		cache.KeyGeneratorConfigPath + ".sessions": container.Bag{
			factory.ConfigFieldDriver: field.Driver,
			field.ConfigFieldPrefix:   "session:",
			field.ConfigFieldType:     false,
			// sessions are keyed by their Token field, not by Id
			field.ConfigFieldField: "Token",
		},
		cache.AdaptorConfigPath + ".products": container.Bag{
			factory.ConfigFieldDriver: redis.Driver,
			// redis.ConfigFieldConnection names the connection, in the
			// redis connection factory
			redis.ConfigFieldConnection: "cache",
			// cache.ConfigFieldKeyGenerator names the key generator, in
			// the key generator factory; cache.ConfigFieldSerializer,
			// left out, takes the default "json" serializer
			cache.ConfigFieldKeyGenerator: "products",
		},
		cache.AdaptorConfigPath + ".sessions": container.Bag{
			factory.ConfigFieldDriver:     redis.Driver,
			redis.ConfigFieldConnection:   "cache",
			cache.ConfigFieldKeyGenerator: "sessions",
		},
		// an adaptor of a connection nobody configured, to show the error
		cache.AdaptorConfigPath + ".orphan": container.Bag{
			factory.ConfigFieldDriver:   redis.Driver,
			redis.ConfigFieldConnection: "nope",
		},
	} {
		if err := values.Set(path, value); err != nil {
			return err
		}
	}

	a := app.New(values)
	defer func() {
		// the bundles close in reverse registration order: the cache
		// factories first, then the redis connections they use
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The redis bundles come first, so that they close last, after the
	// cache adaptors using their connections.
	fmt.Println("1. Register the redis and cache bundles")
	for _, b := range []flam.IBundle{
		flamredis.NewBundle(), mini.NewBundle(),
		cache.NewBundle(), json.NewBundle(), field.NewBundle(), redis.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	return a.Invoke(func(adaptors flam.ICacheAdaptorFactory, connections flam.IRedisConnectionFactory) error {
		ctx := context.Background()
		products, err := adaptors.Get("products")
		if err != nil {
			return err
		}
		sessions, err := adaptors.Get("sessions")
		if err != nil {
			return err
		}
		// the connection of the adaptors, to look into its server
		conn, err := connections.Get("cache")
		if err != nil {
			return err
		}
		server, _ := mini.Server(conn)

		fmt.Println("2. Cache objects and look at the server")
		if err := products.Set(ctx,
			&product{Id: 7, Name: "lamp", Price: 19.9},
			&product{Id: 8, Name: "desk", Price: 120},
		); err != nil {
			return err
		}
		if err := sessions.Set(ctx, &session{Token: "abc", UserId: 7}); err != nil {
			return err
		}
		// each object is a string key holding its JSON encoding
		fmt.Println("   server keys:", server.Keys())
		raw, _ := server.Get("shop:7")
		fmt.Println("   shop:7 =", raw)

		// Get reads every object in one MGET.
		lamp, ghost := &product{Id: 7}, &product{Id: 9}
		found, err := products.Get(ctx, lamp, ghost)
		if err != nil {
			return err
		}
		fmt.Printf("   Get(7, 9) = %+v, found %v; found %v\n", *lamp, found[0] != nil, found[1] != nil)

		// SetEphemeral sets the values with a Redis TTL; fast forwarding
		// the in-memory server expires them without waiting.
		fmt.Println("3. Ephemeral values expire with the Redis TTL")
		if err := sessions.SetEphemeral(ctx, 15*time.Minute, &session{Token: "tmp", UserId: 8}); err != nil {
			return err
		}
		fmt.Println("   TTL of session:tmp =", server.TTL("session:tmp"))
		server.FastForward(15 * time.Minute)
		has, err := sessions.Has(ctx, &session{Token: "tmp"}, &session{Token: "abc"})
		if err != nil {
			return err
		}
		fmt.Println("   15m later, Has(tmp, abc) =", has)

		fmt.Println("4. Del removes the keys")
		if err := products.Del(ctx, &product{Id: 8}); err != nil {
			return err
		}
		fmt.Println("   server keys:", server.Keys())

		fmt.Println("5. Errors")
		// A value the serializer cannot decode, such as written by
		// another program, fails Get with cache.ErrDeserialize, changing
		// no object.
		if err := server.Set("shop:7", "not json"); err != nil {
			return err
		}
		if _, err := products.Get(ctx, &product{Id: 7}); errors.Is(err, cache.ErrDeserialize) {
			fmt.Println("   Get of a corrupted value:", err)
		}
		// An adaptor of a missing connection cannot be created.
		if _, err := adaptors.Get("orphan"); errors.Is(err, redis.ErrConnection) {
			fmt.Println("   Get(orphan):", err)
		}
		return nil
	})
}
