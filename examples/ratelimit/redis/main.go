// Command redis shows the redis rate limit store: the token buckets held
// in a Redis server, so that the instances of an application sharing the
// server limit a client across them all. Two stores stand for two
// instances; the example then looks into the server to show how a bucket
// is stored.
//
// Run it from the root of the repository:
//
//	go run ./examples/ratelimit/redis
//
// It needs no external service: the Redis server is the in-memory one of
// the mini redis connection driver (miniredis). Against a real server,
// only the connection configuration changes, to the standard redis
// driver, as the redis examples show.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores"
	rlredis "github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/redis"
	flamredis "github.com/cjdias/flam-in-go/pkg/flam/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections/mini"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the whole example, so that its deferred cleanups run before
// main reports an error.
func run() error {
	// The equivalent YAML:
	//
	//	flam:
	//	  redis:
	//	    connections:
	//	      main: {driver: flam.redis.connections.driver.mini}
	//	  ratelimit:
	//	    stores:
	//	      instance-a: {driver: flam.ratelimit.stores.driver.redis, connection: main, prefix: "api:rl:"}
	//	      instance-b: {driver: flam.ratelimit.stores.driver.redis, connection: main, prefix: "api:rl:"}
	//	      other:      {driver: flam.ratelimit.stores.driver.redis, connection: main, prefix: "jobs:rl:"}
	bag := container.Bag{}
	// One Redis connection, of the mini driver: an in-memory server
	// started when the connection is created, on a free local port.
	if err := bag.Set(flamredis.ConnectionConfigPath+".main", container.Bag{
		factory.ConfigFieldDriver: mini.Driver,
	}); err != nil {
		return err
	}
	for id, prefix := range map[string]string{"instance-a": "api:rl:", "instance-b": "api:rl:", "other": "jobs:rl:"} {
		if err := bag.Set(ratelimit.StoreConfigPath+"."+id, container.Bag{
			factory.ConfigFieldDriver: rlredis.Driver,
			// the id of the connection in the redis connection factory
			// ("default" unless set)
			rlredis.ConfigFieldConnection: "main",
			// the prefix of the Redis keys of the buckets ("ratelimit:"
			// unless set): the stores sharing a server and a prefix share
			// their buckets
			rlredis.ConfigFieldPrefix: prefix,
		}); err != nil {
			return err
		}
	}

	a := app.New(bag)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	// The bundles close in the reverse order of their registration:
	// register the redis bundles before the ratelimit ones.
	for _, b := range []flam.IBundle{
		flamredis.NewBundle(), mini.NewBundle(),
		ratelimit.NewBundle(), stores.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	return a.Invoke(func(sf flam.IRateLimitStoreFactory, rf flam.IRedisConnectionFactory) error {
		storeA, err := sf.Get("instance-a")
		if err != nil {
			return err
		}
		storeB, err := sf.Get("instance-b")
		if err != nil {
			return err
		}
		other, err := sf.Get("other")
		if err != nil {
			return err
		}
		conn, err := rf.Get("main")
		if err != nil {
			return err
		}
		// mini.Server returns the miniredis server of a mini connection,
		// to look into its keys.
		server, _ := mini.Server(conn)
		ctx := context.Background()

		// 3 requests in a burst, then one per second.
		limit := flam.RateLimit{Rate: 1, Burst: 3}
		take := func(name string, store flam.IRateLimitStore) error {
			allowed, wait, err := store.Take(ctx, "client-1", limit)
			if err != nil {
				return err
			}
			if allowed {
				fmt.Printf("   %-10s take client-1: allowed\n", name)
			} else {
				fmt.Printf("   %-10s take client-1: refused, retry in ~%s\n", name, wait.Round(100*time.Millisecond))
			}
			return nil
		}

		// 1. The two instances share the bucket of client-1: the burst of
		// 3 is spent across them both.
		fmt.Println("1. client-1 sends its requests to both instances, under 3 in a burst then 1/s")
		for _, step := range []struct {
			name  string
			store flam.IRateLimitStore
		}{{"instance-a", storeA}, {"instance-b", storeB}, {"instance-a", storeA}, {"instance-b", storeB}} {
			if err := take(step.name, step.store); err != nil {
				return err
			}
		}

		// 2. How the bucket is stored: a single key, of the prefix and
		// the key, holding the time, in microseconds since the Unix epoch,
		// the bucket is full again, updated atomically by a Lua script,
		// and expiring then, so that the server holds the buckets of the
		// active keys only.
		value, _ := server.Get("api:rl:client-1")
		fmt.Println("2. the server holds api:rl:client-1 =", value)
		if micros, err := strconv.ParseInt(value, 10, 64); err == nil {
			fmt.Printf("   the bucket is full again in ~%s\n", time.Until(time.UnixMicro(micros)).Round(100*time.Millisecond))
		}
		fmt.Println("   expiring in", server.TTL("api:rl:client-1").Round(100*time.Millisecond))

		// 3. Another prefix, another bucket.
		fmt.Println("3. the store of the jobs:rl: prefix has a bucket of its own")
		if err := take("other", other); err != nil {
			return err
		}

		// 4. When the server fails, Take fails with ratelimit.ErrStorage.
		// Whether to let the request through then, failing open, or to
		// refuse it, failing closed, is the choice of the caller.
		server.SetError("server down")
		_, _, err = storeA.Take(ctx, "client-1", limit)
		fmt.Println("4. with the server failing: errors.Is(err, ratelimit.ErrStorage) =", errors.Is(err, ratelimit.ErrStorage))
		server.SetError("")
		return nil
	})
}
