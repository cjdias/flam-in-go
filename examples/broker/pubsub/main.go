// Command pubsub shows the broker feature over Redis Pub/Sub: publishing
// messages with headers, subscribing several handlers that each receive
// every message (a broadcast), carrying typed values as JSON, and the "at
// most once" delivery of Pub/Sub, where a message nobody listens to, or
// whose handler fails, is lost.
//
// Run it from the root of the repository:
//
//	go run ./examples/broker/pubsub
//
// It needs no external service: the Redis server is miniredis, started in
// the process by the "mini" redis connection driver.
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
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections/mini"
)

// timeout bounds every wait of the example, so that a broken run fails
// rather than hanging.
const timeout = 5 * time.Second

// OrderCreated is the typed event the example carries as JSON with
// broker.PublishJSON and broker.SubscribeJSON. The broker itself only moves
// bytes: the JSON helpers encode and decode the value around it.
type OrderCreated struct {
	Id    int     `json:"id"`
	Total float64 `json:"total"`
}

// received is what the handlers of the example report to the main
// goroutine: the name of the subscriber and the message it got.
type received struct {
	subscriber string
	msg        flam.IBrokerMessage
}

// collect returns a broker handler reporting each message it receives on
// the channel, under the name of the subscriber, then returning the error
// of fail, nil when fail is nil. A handler returning nil acknowledges its
// message; returning an error leaves it unacknowledged, which, with Redis
// Pub/Sub, simply loses it.
//
// The handlers of a subscription run in a goroutine of the subscription,
// one message at a time, so that reporting through a channel is the
// simplest way for the main goroutine to wait for them.
func collect(name string, ch chan<- received, fail error) flam.BrokerHandler {
	return func(_ context.Context, msg flam.IBrokerMessage) error {
		ch <- received{subscriber: name, msg: msg}
		return fail
	}
}

// next waits for the next message reported on the channel.
func next(ch <-chan received) received {
	select {
	case r := <-ch:
		return r
	case <-time.After(timeout):
		log.Fatal("no message received in time")
		return received{}
	}
}

func main() {
	// The configuration of the example, given inline. In YAML it reads:
	//
	//	flam:
	//	  redis:
	//	    connections:
	//	      default: {driver: flam.redis.connections.driver.mini}
	//	  broker:
	//	    brokers:
	//	      events: {driver: flam.broker.brokers.driver.redis, connection: default, mode: pubsub}
	//
	// The redis connection "default" uses the mini driver: an in-memory
	// Redis server started when the connection is created. The broker
	// "events" uses the redis broker driver over that connection, in the
	// Pub/Sub mode (PUBLISH and SUBSCRIBE), its default mode, set here to
	// make it visible.
	cfg := container.Bag{}
	must(cfg.Set(redis.ConnectionConfigPath+".default", container.Bag{
		factory.ConfigFieldDriver: mini.Driver,
	}))
	must(cfg.Set(broker.BrokerConfigPath+".events", container.Bag{
		factory.ConfigFieldDriver:         brokerredis.Driver,
		brokerredis.ConfigFieldConnection: "default",
		brokerredis.ConfigFieldMode:       brokerredis.ModePubSub,
	}))

	a := app.New(cfg)
	defer func() {
		// Closing the application closes the broker factory, and so the
		// brokers and their subscriptions, then the redis connections, in
		// the reverse order of the registration of their bundles.
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The bundles of the example, registered in dependency order:
	//   - redis provides the IRedisConnectionFactory, and mini its
	//     in-memory connection driver;
	//   - broker provides the IBrokerFactory, and brokerredis its redis
	//     driver. The bundle of pkg/flam/broker/brokers registers every
	//     broker driver at once (redis, nats and kafka) instead.
	for _, b := range []flam.IBundle{redis.NewBundle(), mini.NewBundle(), broker.NewBundle(), brokerredis.NewBundle()} {
		must(a.RegisterBundle(b))
	}
	must(a.Boot())

	// The broker factory creates the broker "events" from its
	// configuration on first use, and keeps it for the following calls.
	var events flam.IBroker
	must(a.Invoke(func(brokers flam.IBrokerFactory) (err error) {
		events, err = brokers.Get("events")
		return err
	}))
	ctx := context.Background()

	// Every broker of the built-in drivers tells whether it broadcasts:
	// whether every subscription receives every message. Redis Pub/Sub
	// does; the code needing it, such as cache invalidation, checks it.
	if b, ok := events.(flam.IBrokerBroadcaster); ok {
		fmt.Println("1. the broker", events.Id(), "broadcasts:", b.Broadcasts())
	}

	// Two subscriptions to the same topic: with Pub/Sub, both receive
	// each message. Subscribe returns once the subscription is in place,
	// so that a message published afterwards reaches it.
	fmt.Println("2. two subscriptions to the topic \"orders\"")
	ch := make(chan received, 10)
	first, err := events.Subscribe(ctx, "orders", collect("first", ch, nil))
	must(err)
	_, err = events.Subscribe(ctx, "orders", collect("second", ch, nil))
	must(err)

	// Publish sends opaque bytes, with string headers, which may be nil.
	// The redis driver wraps both in a JSON envelope on the channel, so
	// that the headers travel along with the payload.
	fmt.Println("3. publishing one message with a header")
	must(events.Publish(ctx, "orders", []byte("order #1"), map[string]string{"source": "example"}))
	for range 2 {
		r := next(ch)
		// Pub/Sub gives no message id, so that Id returns "".
		fmt.Printf("   %s received %q on %q, header source=%q, id=%q\n",
			r.subscriber, r.msg.Payload(), r.msg.Topic(), r.msg.Headers()["source"], r.msg.Id())
	}

	// Closing a subscription stops its handler; Done is closed once it
	// ended, and Err tells why: nil when closed, or when its context is
	// done.
	fmt.Println("4. closing the first subscription")
	must(first.Close())
	<-first.Done()
	fmt.Println("   first ended, Err() =", first.Err())
	must(events.Publish(ctx, "orders", []byte("order #2"), nil))
	r := next(ch)
	fmt.Printf("   only %s received %q\n", r.subscriber, r.msg.Payload())

	// broker.PublishJSON and broker.SubscribeJSON carry typed values: the
	// handler gets the decoded value along with the message. A payload
	// that does not decode is never given to the handler: the
	// subscription drops it, as delivering it again would fail again.
	fmt.Println("5. typed values with PublishJSON and SubscribeJSON")
	typed := make(chan OrderCreated, 1)
	sub, err := broker.SubscribeJSON(ctx, events, "orders.created",
		func(_ context.Context, _ flam.IBrokerMessage, order OrderCreated) error {
			typed <- order
			return nil
		})
	must(err)
	must(events.Publish(ctx, "orders.created", []byte("not json"), nil)) // dropped
	must(broker.PublishJSON(ctx, events, "orders.created", OrderCreated{Id: 7, Total: 42.5}, nil))
	select {
	case order := <-typed:
		fmt.Printf("   decoded %+v (the payload \"not json\" was dropped)\n", order)
	case <-time.After(timeout):
		log.Fatal("no typed message received in time")
	}
	must(sub.Close())

	// Pub/Sub delivers at most once, to the subscriptions in place: a
	// message published while nobody listens is lost, and so is a
	// message whose handler fails, as nothing keeps it to deliver it
	// again.
	fmt.Println("6. at most once delivery")
	must(events.Publish(ctx, "audit", []byte("nobody listens"), nil))
	failing := make(chan received, 10)
	sub, err = events.Subscribe(ctx, "audit", collect("auditor", failing, errors.New("audit store down")))
	must(err)
	must(events.Publish(ctx, "audit", []byte("fails once"), nil))
	must(events.Publish(ctx, "audit", []byte("after the failure"), nil))
	// The first message the auditor sees is the one published after it
	// subscribed; the failed message is not delivered again: the next
	// one is the message published after it.
	fmt.Printf("   auditor received %q, its handler failed\n", next(failing).msg.Payload())
	fmt.Printf("   auditor then received %q: the failed message is lost\n", next(failing).msg.Payload())
	must(sub.Close())

	// The brokers check their arguments: an empty topic fails with
	// broker.ErrInvalidTopic.
	err = events.Publish(ctx, "", []byte("x"), nil)
	fmt.Println("7. publishing on an empty topic fails with ErrInvalidTopic:", errors.Is(err, broker.ErrInvalidTopic))
}

// must ends the program on an unexpected error, keeping the example
// focused on the feature rather than on error handling.
func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
