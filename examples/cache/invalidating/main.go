// Command invalidating shows the invalidating cache adaptor of flam, which
// keeps the in-process caches of several processes consistent: each
// process caches in a fast memory adaptor, and the invalidating adaptor
// wrapping it publishes the keys it changes on a broker, so that the other
// processes remove their copies. It covers the wiring of the adaptors and
// of a Redis Pub/Sub broker, the propagation of Del and Set, the cache
// fills of a Loader that publish nothing, and the error of a broker that
// does not broadcast.
//
// Run it from the root of the repository:
//
//	go run ./examples/cache/invalidating
//
// It needs no external service: the broker is a redis one in the pubsub
// mode, over a connection of the mini driver, an in-memory Redis server.
// The two "processes" are two pairs of adaptors of one program, node_a
// and node_b, each wrapping a memory adaptor of its own, as two replicas
// of a service would, each in its process, sharing a Redis server.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/broker"
	brokerredis "github.com/cjdias/flam-in-go/pkg/flam/broker/brokers/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/cache"
	"github.com/cjdias/flam-in-go/pkg/flam/cache/adaptors/invalidating"
	"github.com/cjdias/flam-in-go/pkg/flam/cache/adaptors/memory"
	"github.com/cjdias/flam-in-go/pkg/flam/cache/key_generators/field"
	"github.com/cjdias/flam-in-go/pkg/flam/cache/serializers/json"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	flamredis "github.com/cjdias/flam-in-go/pkg/flam/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections/mini"
)

// user is the cached object, keyed by its Id.
type user struct {
	Id   int
	Name string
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
	//	      main: {driver: flam.redis.connections.driver.mini}
	//	  broker:
	//	    brokers:
	//	      events:  {driver: flam.broker.brokers.driver.redis, connection: main, mode: pubsub}
	//	      jobs:    {driver: flam.broker.brokers.driver.redis, connection: main, mode: streams}
	//	  cache:
	//	    adaptors:
	//	      local_a: {driver: flam.cache.adaptors.driver.memory}
	//	      local_b: {driver: flam.cache.adaptors.driver.memory}
	//	      node_a:  {driver: flam.cache.adaptors.driver.invalidating, adaptor: local_a, broker: events, topic: users}
	//	      node_b:  {driver: flam.cache.adaptors.driver.invalidating, adaptor: local_b, broker: events, topic: users}
	//	      wrong:   {driver: flam.cache.adaptors.driver.invalidating, adaptor: local_a, broker: jobs}
	//
	// In a real deployment, each process configures one memory adaptor
	// and one invalidating adaptor, of the same ids and topic in every
	// process.
	values := container.Bag{}
	for path, value := range map[string]any{
		flamredis.ConnectionConfigPath + ".main": container.Bag{
			factory.ConfigFieldDriver: mini.Driver,
		},
		// The broker must deliver every message to every process: a redis
		// broker in the pubsub mode (its default mode) does.
		broker.BrokerConfigPath + ".events": container.Bag{
			factory.ConfigFieldDriver:         brokerredis.Driver,
			brokerredis.ConfigFieldConnection: "main",
			brokerredis.ConfigFieldMode:       brokerredis.ModePubSub,
		},
		// In the streams mode, a message goes to one consumer of a group
		// only: no use to invalidate the caches of every process.
		broker.BrokerConfigPath + ".jobs": container.Bag{
			factory.ConfigFieldDriver:         brokerredis.Driver,
			brokerredis.ConfigFieldConnection: "main",
			brokerredis.ConfigFieldMode:       brokerredis.ModeStreams,
		},
		// the in-process caches, one per "process"
		cache.AdaptorConfigPath + ".local_a": container.Bag{factory.ConfigFieldDriver: memory.Driver},
		cache.AdaptorConfigPath + ".local_b": container.Bag{factory.ConfigFieldDriver: memory.Driver},
		cache.AdaptorConfigPath + ".node_a": container.Bag{
			factory.ConfigFieldDriver: invalidating.Driver,
			// the adaptor wrapped, which must be keyed, as the memory
			// and redis ones are; the invalidating adaptor takes no
			// serializer nor key generator, using those of this one
			invalidating.ConfigFieldAdaptor: "local_a",
			// the broker carrying the keys, in the broker factory
			invalidating.ConfigFieldBroker: "events",
			// the topic of the keys, invalidating.TopicPrefix followed
			// by the adaptor id when left out: give the same one to the
			// adaptors of every process caching the same objects
			invalidating.ConfigFieldTopic: "users",
			// whether Set publishes the keys it stores too, as their
			// value changed (invalidating.DefaultPublishSet, true, when
			// left out)
			invalidating.ConfigFieldPublishSet: true,
		},
		cache.AdaptorConfigPath + ".node_b": container.Bag{
			factory.ConfigFieldDriver:       invalidating.Driver,
			invalidating.ConfigFieldAdaptor: "local_b",
			invalidating.ConfigFieldBroker:  "events",
			invalidating.ConfigFieldTopic:   "users",
		},
		cache.AdaptorConfigPath + ".wrong": container.Bag{
			factory.ConfigFieldDriver:       invalidating.Driver,
			invalidating.ConfigFieldAdaptor: "local_a",
			invalidating.ConfigFieldBroker:  "jobs",
		},
	} {
		if err := values.Set(path, value); err != nil {
			return err
		}
	}

	a := app.New(values)
	defer func() {
		// in reverse registration order: the cache adaptors close first,
		// ending their subscriptions, then the brokers, then the redis
		// connections
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	fmt.Println("1. Register the redis, broker and cache bundles")
	for _, b := range []flam.IBundle{
		flamredis.NewBundle(), mini.NewBundle(),
		broker.NewBundle(), brokerredis.NewBundle(),
		cache.NewBundle(), json.NewBundle(), field.NewBundle(),
		memory.NewBundle(), invalidating.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	return a.Invoke(func(adaptors flam.ICacheAdaptorFactory) error {
		ctx := context.Background()
		// Creating an invalidating adaptor subscribes it to its topic;
		// getting it creates the memory adaptor it wraps too.
		var nodeA, nodeB, localA, localB flam.ICacheAdaptor
		for id, target := range map[string]*flam.ICacheAdaptor{
			"node_a": &nodeA, "node_b": &nodeB, "local_a": &localA, "local_b": &localB,
		} {
			adaptor, err := adaptors.Get(id)
			if err != nil {
				return err
			}
			*target = adaptor
		}

		// has tells whether the local cache holds the user.
		has := func(local flam.ICacheAdaptor, id int) bool {
			found, err := local.Has(ctx, &user{Id: id})
			return err == nil && found[0]
		}
		// waitGone waits until the local cache no longer holds the user,
		// as the broker delivers the keys asynchronously, polling for 5s
		// at most rather than sleeping for a fixed time.
		waitGone := func(local flam.ICacheAdaptor, id int) bool {
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				if !has(local, id) {
					return true
				}
				time.Sleep(10 * time.Millisecond)
			}
			return false
		}

		// Both processes cached users 1 and 2, as on their reads.
		fmt.Println("2. Both processes cache the users")
		for _, local := range []flam.ICacheAdaptor{localA, localB} {
			if err := local.Set(ctx, &user{Id: 1, Name: "ann"}, &user{Id: 2, Name: "bob"}); err != nil {
				return err
			}
		}
		fmt.Println("   A holds 1:", has(localA, 1), " B holds 1:", has(localB, 1))

		// A removes user 1, as after deleting it in the database: its own
		// cache drops it at once, and B drops it once the broker
		// delivered the key.
		fmt.Println("3. Del on A removes the value from B too")
		if err := nodeA.Del(ctx, &user{Id: 1}); err != nil {
			return err
		}
		fmt.Println("   A holds 1:", has(localA, 1))
		fmt.Println("   B dropped 1:", waitGone(localB, 1))

		// B updates user 2: it stores the new value, and A drops its old
		// copy, to read the new one from the source on its next read.
		fmt.Println("4. Set on B evicts the stale value of A")
		if err := nodeB.Set(ctx, &user{Id: 2, Name: "bob (renamed)"}); err != nil {
			return err
		}
		fmt.Println("   A dropped 2:", waitGone(localA, 2))
		fresh := &user{Id: 2}
		if _, err := nodeB.Get(ctx, fresh); err != nil {
			return err
		}
		fmt.Println("   B keeps its own new value:", fresh.Name)

		// A Loader stores what it loads as a cache fill: a copy of the
		// source, no change to it, so that its keys are not published,
		// lest the processes loading the same key evict each other.
		fmt.Println("5. The fills of a Loader publish nothing")
		if err := localA.Set(ctx, &user{Id: 3, Name: "carl"}); err != nil {
			return err
		}
		loader, err := cache.NewLoader(nodeB, func(_ context.Context, u *user) error {
			u.Name = "carl"
			return nil
		}, cache.WithTTL(time.Minute))
		if err != nil {
			return err
		}
		carl := &user{Id: 3}
		if err := loader.Get(ctx, carl); err != nil {
			return err
		}
		// The messages of a topic arrive in the order they were
		// published: once a Del published by B after the fill reached A,
		// a message of the fill would have reached A too. A still
		// holding user 3 then shows that the fill published nothing.
		if err := localA.Set(ctx, &user{Id: 99}); err != nil {
			return err
		}
		if err := nodeB.Del(ctx, &user{Id: 99}); err != nil {
			return err
		}
		if !waitGone(localA, 99) {
			return errors.New("the Del of B never reached A")
		}
		fmt.Println("   B loaded", carl.Name, "and A still holds its copy:", has(localA, 3))

		// The adaptor of a broker sharing its messages among the
		// subscriptions of a group cannot be created.
		fmt.Println("6. A broker that does not broadcast is refused")
		if _, err := adaptors.Get("wrong"); errors.Is(err, invalidating.ErrNotBroadcast) {
			fmt.Println("   Get(wrong):", err)
		}
		return nil
	})
}
