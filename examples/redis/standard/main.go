// Command standard shows the redis feature of flam with the standard
// driver, connecting to a real Redis server over TCP: configuring the
// address, the database and the go-redis options of a connection, running
// commands and transactions on it, and seeing that creating a connection
// does not reach the server, so that an unreachable one fails the commands
// instead.
//
// Run it from the root of the repository, giving the address of a Redis
// server in the FLAM_EXAMPLE_REDIS_ADDR environment variable:
//
//	FLAM_EXAMPLE_REDIS_ADDR=127.0.0.1:6379 go run ./examples/redis/standard
//
// such as of a server started with
// `docker run --rm -p 6379:6379 redis:7`. Without the variable it prints
// how to run it and exits. It writes keys prefixed "flam-example:" in
// database 15 of the server, and removes them at the end.
package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections/standard"
)

// addrEnv is the environment variable holding the host:port of the Redis
// server of the example.
const addrEnv = "FLAM_EXAMPLE_REDIS_ADDR"

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the whole example, so that its deferred cleanups run before
// main exits, even when a step fails.
func run() error {
	addr := os.Getenv(addrEnv)
	if addr == "" {
		fmt.Println("This example needs a Redis server. Run it with:")
		fmt.Println()
		fmt.Println("   " + addrEnv + "=127.0.0.1:6379 go run ./examples/redis/standard")
		return nil
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("%s: %w", addrEnv, err)
	}

	// The equivalent YAML of the configuration is:
	//
	//	flam:
	//	  redis:
	//	    connections:
	//	      main:
	//	        driver: flam.redis.connections.driver.standard
	//	        host: 127.0.0.1
	//	        port: 6379
	//	        database: 15
	//	        client_name: flam-example
	//	        pool_size: 5
	//	        dial_timeout: 2s
	//	        read_timeout: 1s
	//	        write_timeout: 1s
	//	        max_retries: 1
	//	      unreachable:
	//	        driver: flam.redis.connections.driver.standard
	//	        port: 1
	//	        dial_timeout: 200ms
	//	        max_retries: -1
	values := container.Bag{}
	for path, value := range map[string]any{
		redis.ConnectionConfigPath + ".main": container.Bag{
			factory.ConfigFieldDriver: standard.Driver,
			// the fields of the standard driver: the network, "tcp"
			// by default or "unix" for a socket, the host, and the port,
			// a number or a string holding one
			standard.ConfigFieldHost: host,
			standard.ConfigFieldPort: port,
			// the fields shared by every redis driver, documented in the
			// redis package, each setting the go-redis option of the
			// same name; a missing one keeps the go-redis default
			redis.ConfigFieldDatabase:   15,
			redis.ConfigFieldClientName: "flam-example",
			redis.ConfigFieldPoolSize:   5,
			// durations are time.Duration values or strings such as "2s"
			redis.ConfigFieldDialTimeout:  "2s",
			redis.ConfigFieldReadTimeout:  time.Second,
			redis.ConfigFieldWriteTimeout: time.Second,
			redis.ConfigFieldMaxRetries:   1,
			// redis.ConfigFieldUsername and redis.ConfigFieldPassword
			// hold the credentials of a protected server
		},
		// a connection to a port nobody listens on, which still is
		// created without error, as go-redis connects lazily; the host
		// takes its default, 127.0.0.1, and max_retries -1 disables the
		// retries of a failed command
		redis.ConnectionConfigPath + ".unreachable": container.Bag{
			factory.ConfigFieldDriver:    standard.Driver,
			standard.ConfigFieldPort:     1,
			redis.ConfigFieldDialTimeout: "200ms",
			redis.ConfigFieldMaxRetries:  -1,
		},
	} {
		if err := values.Set(path, value); err != nil {
			return err
		}
	}

	a := app.New(values)
	defer func() {
		// closes the connection factory, and so the pools of its
		// connections
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	fmt.Println("1. Register the redis bundle and the standard driver")
	for _, b := range []flam.IBundle{redis.NewBundle(), standard.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	return a.Invoke(func(connections flam.IRedisConnectionFactory) error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		fmt.Println("2. Get the connection \"main\" and ping the server")
		conn, err := connections.Get("main")
		if err != nil {
			return err
		}
		o := conn.Options()
		fmt.Printf("   %s, database %d, pool of %d\n", o.Addr, o.DB, o.PoolSize)
		if err := conn.Ping(ctx).Err(); err != nil {
			return err
		}
		fmt.Println("   PING =", conn.Ping(ctx).Val())

		// every key of the example, removed at the end
		keys := []string{"flam-example:counter", "flam-example:list"}
		defer func() {
			if err := conn.Del(context.Background(), keys...).Err(); err != nil {
				log.Println("cleanup:", err)
			}
		}()

		fmt.Println("3. Run commands")
		if err := conn.Set(ctx, keys[0], 10, time.Minute).Err(); err != nil {
			return err
		}
		fmt.Println("   INCRBY counter 5 =", conn.IncrBy(ctx, keys[0], 5).Val())
		fmt.Println("   TTL counter      =", conn.TTL(ctx, keys[0]).Val().Round(time.Second))

		// A transaction pipeline wraps its commands in MULTI and EXEC, so
		// that they run together, with no command of another client in
		// between.
		fmt.Println("4. Run a transaction")
		tx := conn.TxPipeline()
		tx.RPush(ctx, keys[1], "a", "b", "c")
		length := tx.LLen(ctx, keys[1])
		if _, err := tx.Exec(ctx); err != nil {
			return err
		}
		fmt.Println("   RPUSH + LLEN list =", length.Val())

		// PoolStats tells how the pool of the connection is used.
		stats := conn.PoolStats()
		fmt.Printf("   pool: %d connections, %d idle\n", stats.TotalConns, stats.IdleConns)

		// Getting "unreachable" succeeds: no connection is opened until
		// the first command, which fails.
		fmt.Println("5. An unreachable server fails the commands, not the creation")
		unreachable, err := connections.Get("unreachable")
		if err != nil {
			return err
		}
		fmt.Println("   Get(unreachable) succeeded, for", unreachable.Options().Addr)
		if err := unreachable.Ping(ctx).Err(); err != nil {
			fmt.Println("   PING fails:", err)
		}
		return nil
	})
}
