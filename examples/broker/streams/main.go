// Command streams shows the broker feature over Redis Streams: messages
// kept in a stream and read through consumer groups, so that each group
// receives every message while the subscriptions of a group share them,
// and the "at least once" delivery of Streams, where a message whose
// handler fails stays pending and is delivered again.
//
// Run it from the root of the repository:
//
//	go run ./examples/broker/streams
//
// It needs no external service: the Redis server is miniredis, started in
// the process by the "mini" redis connection driver.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync/atomic"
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

// received is what the handlers of the example report to the main
// goroutine: the name of the subscriber and the message it got.
type received struct {
	subscriber string
	msg        flam.IBrokerMessage
}

// collect returns a broker handler reporting each message it receives on
// the channel, under the name of the subscriber. A handler returning nil
// acknowledges its message: the redis driver then runs XACK, removing it
// from the pending entries of the group.
func collect(name string, ch chan<- received) flam.BrokerHandler {
	return func(_ context.Context, msg flam.IBrokerMessage) error {
		ch <- received{subscriber: name, msg: msg}
		return nil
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

// streamsBroker returns the configuration of a redis broker in the
// streams mode, of the consumer group. In YAML, the broker "billing"
// below reads:
//
//	billing:
//	  driver: flam.broker.brokers.driver.redis
//	  connection: default
//	  mode: streams
//	  group: billing
//	  start: all
//	  block: 100ms
//	  claim_idle: 300ms
//	  max_len: 1000
func streamsBroker(group string) container.Bag {
	return container.Bag{
		factory.ConfigFieldDriver:         brokerredis.Driver,
		brokerredis.ConfigFieldConnection: "default",
		// The streams mode publishes with XADD on the stream of the topic
		// and subscribes with XREADGROUP in a consumer group.
		brokerredis.ConfigFieldMode: brokerredis.ModeStreams,
		// The consumer group of the subscriptions of the broker: every
		// group receives every message, and the subscriptions of a group
		// share them. It defaults to the broker id.
		brokerredis.ConfigFieldGroup: group,
		// A group created by a subscription reads every entry of the
		// stream ("all"), rather than only the entries added after its
		// creation ("new", the default), so that the messages published
		// before the first subscription are not missed.
		brokerredis.ConfigFieldStart: brokerredis.StartAll,
		// A read waits for new entries for this long at most, which bounds
		// the time closing a subscription takes. It defaults to 1s.
		brokerredis.ConfigFieldBlock: "100ms",
		// An entry delivered but not acknowledged, as its handler failed,
		// is claimed again with XAUTOCLAIM once idle for this long, and
		// delivered again. It defaults to 30s; it is short here so that
		// the example ends quickly. 0 never claims them.
		brokerredis.ConfigFieldClaimIdle: "300ms",
		// The streams are trimmed to about this length when publishing,
		// so that they do not grow forever. 0, the default, never trims.
		brokerredis.ConfigFieldMaxLen: 1000,
	}
}

func main() {
	// The configuration of the example: a redis connection "default" of
	// the mini driver, an in-memory Redis server, and two streams
	// brokers, "billing" and "shipping", of two consumer groups:
	//
	//	flam:
	//	  redis:
	//	    connections:
	//	      default: {driver: flam.redis.connections.driver.mini}
	//	  broker:
	//	    brokers:
	//	      billing: {...}   # see streamsBroker
	//	      shipping: {...}
	cfg := container.Bag{}
	must(cfg.Set(redis.ConnectionConfigPath+".default", container.Bag{factory.ConfigFieldDriver: mini.Driver}))
	must(cfg.Set(broker.BrokerConfigPath+".billing", streamsBroker("billing")))
	must(cfg.Set(broker.BrokerConfigPath+".shipping", streamsBroker("shipping")))

	a := app.New(cfg)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	for _, b := range []flam.IBundle{redis.NewBundle(), mini.NewBundle(), broker.NewBundle(), brokerredis.NewBundle()} {
		must(a.RegisterBundle(b))
	}
	must(a.Boot())

	var billing, shipping flam.IBroker
	must(a.Invoke(func(brokers flam.IBrokerFactory) (err error) {
		if billing, err = brokers.Get("billing"); err != nil {
			return err
		}
		shipping, err = brokers.Get("shipping")
		return err
	}))
	ctx := context.Background()

	// A streams broker does not broadcast: each message goes to one
	// subscription of each group.
	fmt.Println("1. billing broadcasts:", billing.(flam.IBrokerBroadcaster).Broadcasts())

	// The messages are stored in the stream "orders": publishing before
	// anybody subscribes loses nothing, as the groups start from the
	// beginning of the stream (start: all).
	fmt.Println("2. publishing two messages before anybody subscribes")
	for _, payload := range []string{"order #1", "order #2"} {
		must(billing.Publish(ctx, "orders", []byte(payload), map[string]string{"tenant": "acme"}))
	}

	// Two subscriptions in the group "billing" and one in "shipping": the
	// billing subscriptions share the messages, each one going to one of
	// them, while the shipping one receives them all. Any broker may
	// publish on the stream: the group is a matter of the subscriber.
	fmt.Println("3. two subscriptions in the group billing, one in the group shipping")
	billingCh := make(chan received, 10)
	shippingCh := make(chan received, 10)
	for _, name := range []string{"billing-a", "billing-b"} {
		_, err := billing.Subscribe(ctx, "orders", collect(name, billingCh))
		must(err)
	}
	_, err := shipping.Subscribe(ctx, "orders", collect("shipping", shippingCh))
	must(err)
	must(billing.Publish(ctx, "orders", []byte("order #3"), map[string]string{"tenant": "acme"}))
	for range 3 {
		r := next(billingCh)
		// Streams give each message the id of its entry, such as
		// "1700000000000-0", and keep the headers as fields of the entry.
		fmt.Printf("   %s received %q, id %s, tenant %q\n", r.subscriber, r.msg.Payload(), r.msg.Id(), r.msg.Headers()["tenant"])
	}
	for range 3 {
		r := next(shippingCh)
		fmt.Printf("   %s received %q\n", r.subscriber, r.msg.Payload())
	}

	// At least once delivery: a handler returning an error leaves its
	// entry pending in the group. Once idle for claim_idle, a
	// subscription of the group claims it and delivers it again, until a
	// handler succeeds. As a message may thus be handled more than once,
	// the handlers must be idempotent.
	fmt.Println("4. a handler failing twice, then succeeding")
	var attempts atomic.Int32
	done := make(chan struct{})
	sub, err := billing.Subscribe(ctx, "payments", func(_ context.Context, msg flam.IBrokerMessage) error {
		n := attempts.Add(1)
		if n < 3 {
			fmt.Printf("   attempt %d of %q (id %s) fails\n", n, msg.Payload(), msg.Id())
			return errors.New("payment provider unavailable")
		}
		fmt.Printf("   attempt %d of %q (id %s) succeeds, the entry is acknowledged\n", n, msg.Payload(), msg.Id())
		close(done)
		return nil
	})
	must(err)
	started := time.Now()
	must(billing.Publish(ctx, "payments", []byte("charge 42"), nil))
	select {
	case <-done:
		fmt.Printf("   delivered again after claim_idle, handled after %s\n", time.Since(started).Round(100*time.Millisecond))
	case <-time.After(timeout):
		log.Fatal("the failed message was not delivered again in time")
	}

	// A subscription ends when its context is done, too; Err stays nil,
	// as it did not fail.
	fmt.Println("5. ending a subscription with its context")
	subCtx, cancel := context.WithCancel(ctx)
	short, err := shipping.Subscribe(subCtx, "returns", collect("returns", shippingCh))
	must(err)
	cancel()
	<-short.Done()
	fmt.Println("   ended, Err() =", short.Err())
	must(sub.Close())
}

// must ends the program on an unexpected error, keeping the example
// focused on the feature rather than on error handling.
func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
