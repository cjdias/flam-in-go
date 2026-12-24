// Command mini shows the redis feature of flam with the mini driver: Redis
// connections backed by an in-memory Redis server
// (github.com/alicebob/miniredis), started by flam for each connection. It
// covers configuring connections, taking them from the connection factory,
// running commands, inspecting and fast forwarding the in-memory server,
// the isolation of two connections, password protection and the errors of
// the factory.
//
// Run it from the root of the repository:
//
//	go run ./examples/redis/mini
//
// It needs no external service: the mini driver starts its servers in the
// process, on free local ports, and stops them when the application closes.
// It is the driver of tests and local runs; the standard driver, shown by
// examples/redis/standard, reaches a real Redis server with the same
// connection interface, so code written against one runs on the other.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections/mini"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the whole example, so that its deferred cleanups run before
// main exits, even when a step fails.
func run() error {
	// The configuration of the redis feature lives under
	// redis.ConnectionConfigPath ("flam.redis.connections"): one entry per
	// connection id, each naming its driver and the driver fields. The
	// equivalent YAML is:
	//
	//	flam:
	//	  redis:
	//	    connections:
	//	      main:
	//	        driver: flam.redis.connections.driver.mini
	//	        database: 1
	//	      other:
	//	        driver: flam.redis.connections.driver.mini
	//	      secured:
	//	        driver: flam.redis.connections.driver.mini
	//	        password: s3cret
	//	      broken:
	//	        driver: flam.redis.connections.driver.mini
	//	        pool_size: -1
	//
	// The bag is filled with Set and the exported paths and fields of the
	// packages, rather than typed by hand, so that a typo fails to
	// compile.
	values := container.Bag{}
	for path, value := range map[string]any{
		redis.ConnectionConfigPath + ".main": container.Bag{
			// factory.ConfigFieldDriver ("driver") picks the creator of
			// the connection: the mini one here.
			factory.ConfigFieldDriver: mini.Driver,
			// redis.ConfigFieldDatabase is one of the fields shared by
			// every redis driver, each setting the go-redis option of the
			// same name: the connection selects database 1.
			redis.ConfigFieldDatabase: 1,
		},
		// a second connection, with every field taking its default: its
		// server is another one, sharing no data with "main"
		redis.ConnectionConfigPath + ".other": container.Bag{
			factory.ConfigFieldDriver: mini.Driver,
		},
		// a connection whose server requires a password, which the
		// connection itself sends on connecting
		redis.ConnectionConfigPath + ".secured": container.Bag{
			factory.ConfigFieldDriver: mini.Driver,
			redis.ConfigFieldPassword: "s3cret",
		},
		// a connection of an invalid field, to show the error of the
		// creator: a pool cannot hold a negative number of connections
		redis.ConnectionConfigPath + ".broken": container.Bag{
			factory.ConfigFieldDriver: mini.Driver,
			redis.ConfigFieldPoolSize: -1,
		},
	} {
		if err := values.Set(path, value); err != nil {
			return err
		}
	}

	// app.New registers the core bundles; the redis feature is opt-in.
	a := app.New(values)
	defer func() {
		// Closing the application closes the redis bundle, which closes
		// the connection factory: every connection it holds is closed,
		// and the mini driver stops its in-memory server along with it.
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// redis.NewBundle provides the flam.IRedisConnectionFactory, and the
	// driver bundles provide the creators it uses: mini.NewBundle here.
	// connections.NewBundle would register every driver at once, mini and
	// standard.
	fmt.Println("1. Register the redis bundle and the mini driver")
	for _, b := range []flam.IBundle{redis.NewBundle(), mini.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	// The connection factory, like every flam factory, is taken from the
	// container. Invoke calls the function with it.
	return a.Invoke(func(connections flam.IRedisConnectionFactory) error {
		ctx := context.Background()

		// Available lists the ids having a configuration; Stored the ids
		// whose connection was created already. Connections are created
		// lazily, on their first Get.
		fmt.Println("2. Inspect the factory")
		fmt.Println("   Available() =", connections.Available())
		fmt.Println("   Stored()    =", connections.Stored())

		// Get creates the connection on first use and keeps it: later
		// calls return the same one, shared by every consumer. The mini
		// driver starts the server of the connection right now.
		fmt.Println("3. Get the connection \"main\" and run commands")
		conn, err := connections.Get("main")
		if err != nil {
			return err
		}
		fmt.Println("   Stored()    =", connections.Stored())
		fmt.Println("   connected to", conn.Options().Addr, "database", conn.Options().DB)

		// A flam.IRedisConnection has every command of a go-redis
		// client, returning go-redis results: Err() tells the failure,
		// Val() or Result() the value.
		if err := conn.Set(ctx, "greeting", "hello", 0).Err(); err != nil {
			return err
		}
		greeting, err := conn.Get(ctx, "greeting").Result()
		if err != nil {
			return err
		}
		fmt.Println("   GET greeting =", greeting)
		for range 3 {
			if err := conn.Incr(ctx, "visits").Err(); err != nil {
				return err
			}
		}
		fmt.Println("   INCR visits x3 =", conn.Get(ctx, "visits").Val())

		// A missing key is told by the goredis.Nil error, not by an
		// empty value.
		if err := conn.Get(ctx, "missing").Err(); errors.Is(err, goredis.Nil) {
			fmt.Println("   GET missing fails with redis.Nil, as expected")
		}

		// A pipeline sends several commands in one round trip.
		pipe := conn.Pipeline()
		pipe.HSet(ctx, "user:1", "name", "ann", "role", "admin")
		length := pipe.HLen(ctx, "user:1")
		if _, err := pipe.Exec(ctx); err != nil {
			return err
		}
		fmt.Println("   pipelined HSET + HLEN user:1 =", length.Val())

		// mini.Server returns the miniredis server of a mini connection,
		// to look at its data directly, as a test would, or to move its
		// time forward, so that expirations happen without waiting.
		fmt.Println("4. Inspect and fast forward the in-memory server")
		server, ok := mini.Server(conn)
		if !ok {
			return errors.New("not a mini connection")
		}
		// the server reads database 0 unless told otherwise, while the
		// connection selected database 1
		server.Select(1)
		fmt.Println("   server keys of database 1 =", server.Keys())
		if err := conn.Set(ctx, "session", "token", time.Minute).Err(); err != nil {
			return err
		}
		fmt.Println("   TTL session =", conn.TTL(ctx, "session").Val())
		server.FastForward(time.Minute)
		if err := conn.Get(ctx, "session").Err(); errors.Is(err, goredis.Nil) {
			fmt.Println("   after FastForward(1m) the session expired, at once")
		}

		// Each mini connection owns a server of its own: "other" does
		// not see the keys of "main".
		fmt.Println("5. Two connections never share data")
		other, err := connections.Get("other")
		if err != nil {
			return err
		}
		exists, err := other.Exists(ctx, "greeting").Result()
		if err != nil {
			return err
		}
		fmt.Println("   EXISTS greeting on \"other\" =", exists)

		// Generate creates a new connection of a configuration, without
		// storing it in the factory: the caller owns it and closes it.
		// With the mini driver, it is yet another server.
		fresh, err := connections.Generate("main")
		if err != nil {
			return err
		}
		freshKeys := fresh.Keys(ctx, "*").Val()
		if err := fresh.Close(); err != nil {
			return err
		}
		fmt.Println("   a generated \"main\" holds keys", freshKeys)

		// The server of "secured" requires the password: the connection
		// sends it, a client without it is refused.
		fmt.Println("6. A password protected server")
		secured, err := connections.Get("secured")
		if err != nil {
			return err
		}
		fmt.Println("   PING with the password =", secured.Ping(ctx).Val())
		intruder := goredis.NewClient(&goredis.Options{Addr: secured.Options().Addr})
		if err := intruder.Ping(ctx).Err(); err != nil {
			fmt.Println("   PING without it fails:", err)
		}
		if err := intruder.Close(); err != nil {
			return err
		}

		// The errors of a factory are *flam.Error values wrapping the
		// sentinel errors of the factory package or the errors of the
		// creators: errors.Is tells them apart.
		fmt.Println("7. The errors of the factory")
		if _, err := connections.Get("nope"); errors.Is(err, factory.ErrUnknownID) {
			fmt.Println("   Get(nope):", err)
		}
		if _, err := connections.Get("broken"); errors.Is(err, mini.ErrInvalidField) {
			fmt.Println("   Get(broken):", err)
			// flam.ErrorContext merges the context fields of every
			// *flam.Error of the chain, those of the factory and those
			// of the creator below it, the outer ones winning.
			fmt.Println("   context of the error chain:", flam.ErrorContext(err))
		}
		return nil
	})
}
