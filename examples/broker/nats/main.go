// Command nats shows the NATS broker driver: core NATS, broadcasting each
// message to every subscription or sharing them in a queue group, both at
// most once, and JetStream, storing the messages in a stream and
// delivering them at least once through a durable consumer, a failed
// message being delivered again.
//
// Run it from the root of the repository, against a NATS server with
// JetStream enabled, whose URL is given by FLAM_EXAMPLE_NATS_URL:
//
//	docker run --rm -p 4222:4222 nats -js
//	FLAM_EXAMPLE_NATS_URL=nats://127.0.0.1:4222 go run ./examples/broker/nats
//
// Without FLAM_EXAMPLE_NATS_URL, it prints how to run it and exits. It
// creates the JetStream stream FLAM_EXAMPLE, of the subjects "example.>",
// on the server.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"sync/atomic"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/broker"
	brokernats "github.com/cjdias/flam-in-go/pkg/flam/broker/brokers/nats"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// urlEnv is the environment variable holding the URL of the NATS server.
const urlEnv = "FLAM_EXAMPLE_NATS_URL"

// timeout bounds every wait of the example, so that a broken run fails
// rather than hanging.
const timeout = 10 * time.Second

// received is what the handlers of the example report to the main
// goroutine: the name of the subscriber and the message it got.
type received struct {
	subscriber string
	msg        flam.IBrokerMessage
}

// collect returns a broker handler reporting each message it receives on
// the channel, under the name of the subscriber.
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

func main() {
	url := os.Getenv(urlEnv)
	if url == "" {
		fmt.Println("this example needs a NATS server with JetStream; run it with:")
		fmt.Println("  docker run --rm -p 4222:4222 nats -js")
		fmt.Println("  " + urlEnv + "=nats://127.0.0.1:4222 go run ./examples/broker/nats")
		return
	}

	// The configuration of the example: four brokers of the nats driver,
	// each owning its connection to the server. In YAML:
	//
	//	flam:
	//	  broker:
	//	    brokers:
	//	      fanout:   {driver: flam.broker.brokers.driver.nats, url: "nats://127.0.0.1:4222"}
	//	      worker-a: {driver: flam.broker.brokers.driver.nats, url: "...", queue: workers}
	//	      worker-b: {driver: flam.broker.brokers.driver.nats, url: "...", queue: workers}
	//	      stream:
	//	        driver: flam.broker.brokers.driver.nats
	//	        url: "nats://127.0.0.1:4222"
	//	        jetstream: true
	//	        stream: FLAM_EXAMPLE
	//	        subjects: ["example.>"]
	//	        durable: example
	//	        ack_wait: 30s
	//	        max_deliver: 5
	//	        retry_backoff: 200ms
	core := func(queue string) container.Bag {
		return container.Bag{
			factory.ConfigFieldDriver: brokernats.Driver,
			// The URL of the server, or the comma separated URLs of the
			// servers of a cluster.
			brokernats.ConfigFieldURL: url,
			// The time allowed to connect: a broker connects when created,
			// failing when the server is unreachable.
			brokernats.ConfigFieldConnectTimeout: "2s",
			// The queue group of the subscriptions: each message goes to
			// one subscription of the group. Empty, every subscription
			// receives every message.
			brokernats.ConfigFieldQueue: queue,
		}
	}
	cfg := container.Bag{}
	must(cfg.Set(broker.BrokerConfigPath+".fanout", core("")))
	must(cfg.Set(broker.BrokerConfigPath+".worker-a", core("workers")))
	must(cfg.Set(broker.BrokerConfigPath+".worker-b", core("workers")))
	must(cfg.Set(broker.BrokerConfigPath+".stream", container.Bag{
		factory.ConfigFieldDriver: brokernats.Driver,
		brokernats.ConfigFieldURL: url,
		// JetStream rather than core NATS.
		brokernats.ConfigFieldJetStream: true,
		// The stream holding the topics of the broker, created or updated
		// with the subjects when the broker is created. Without subjects,
		// the stream must exist already.
		brokernats.ConfigFieldStream:   "FLAM_EXAMPLE",
		brokernats.ConfigFieldSubjects: []any{"example.>"},
		// The prefix of the durable consumers, one per topic, shared by
		// the subscriptions of the brokers of the same prefix, each
		// message going to one of them. It defaults to the broker id.
		brokernats.ConfigFieldDurable: "example",
		// A message not acknowledged within ack_wait is delivered again;
		// a message whose handler fails is delivered again after
		// retry_backoff, up to max_deliver deliveries in all.
		brokernats.ConfigFieldAckWait:      "30s",
		brokernats.ConfigFieldMaxDeliver:   5,
		brokernats.ConfigFieldRetryBackoff: "200ms",
	}))

	a := app.New(cfg)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	// The broker bundle and the nats driver bundle: unlike the redis
	// driver, the nats driver needs no connection bundle, as each broker
	// owns its connection.
	for _, b := range []flam.IBundle{broker.NewBundle(), brokernats.NewBundle()} {
		must(a.RegisterBundle(b))
	}
	must(a.Boot())

	brokers := map[string]flam.IBroker{}
	must(a.Invoke(func(f flam.IBrokerFactory) error {
		for _, id := range []string{"fanout", "worker-a", "worker-b", "stream"} {
			b, err := f.Get(id)
			if err != nil {
				return err
			}
			brokers[id] = b
		}
		return nil
	}))
	ctx := context.Background()

	// Core NATS without a queue group broadcasts: both subscriptions of
	// the broker receive the message.
	fmt.Println("1. core NATS, no queue group: broadcasts =", brokers["fanout"].(flam.IBrokerBroadcaster).Broadcasts())
	ch := make(chan received, 10)
	for _, name := range []string{"first", "second"} {
		_, err := brokers["fanout"].Subscribe(ctx, "example.news", collect(name, ch))
		must(err)
	}
	must(brokers["fanout"].Publish(ctx, "example.news", []byte("hello all"), map[string]string{"lang": "en"}))
	for range 2 {
		r := next(ch)
		fmt.Printf("   %s received %q, lang %q\n", r.subscriber, r.msg.Payload(), r.msg.Headers()["lang"])
	}

	// A core NATS topic may hold the NATS wildcards: "*" matches one
	// token, ">" the rest. The message tells the subject it came on.
	fmt.Println("2. a wildcard subscription")
	_, err := brokers["fanout"].Subscribe(ctx, "example.users.*", collect("wildcard", ch))
	must(err)
	must(brokers["fanout"].Publish(ctx, "example.users.created", []byte("user 7"), nil))
	r := next(ch)
	fmt.Printf("   %s received %q on the subject %q\n", r.subscriber, r.msg.Payload(), r.msg.Topic())

	// With a queue group, each message goes to one subscription of the
	// group: the two worker brokers, as two instances of a service would,
	// share the messages.
	fmt.Println("3. core NATS, queue group \"workers\": broadcasts =", brokers["worker-a"].(flam.IBrokerBroadcaster).Broadcasts())
	_, err = brokers["worker-a"].Subscribe(ctx, "example.tasks", collect("worker-a", ch))
	must(err)
	_, err = brokers["worker-b"].Subscribe(ctx, "example.tasks", collect("worker-b", ch))
	must(err)
	for i := range 4 {
		must(brokers["fanout"].Publish(ctx, "example.tasks", fmt.Appendf(nil, "task %d", i+1), nil))
	}
	for range 4 {
		r := next(ch)
		fmt.Printf("   %s received %q\n", r.subscriber, r.msg.Payload())
	}

	// JetStream stores the messages, and delivers them at least once: a
	// message whose handler fails is delivered again after
	// retry_backoff. The id of a message is its sequence in the stream,
	// which also stored the core NATS messages published above, as their
	// subjects match the "example.>" subjects of the stream: JetStream
	// captures what is published on its subjects, whoever publishes it.
	fmt.Println("4. JetStream: a handler failing once, then succeeding")
	var attempts atomic.Int32
	done := make(chan struct{})
	sub, err := brokers["stream"].Subscribe(ctx, "example.payments", func(_ context.Context, msg flam.IBrokerMessage) error {
		if attempts.Add(1) == 1 {
			fmt.Printf("   first delivery of %q (sequence %s) fails\n", msg.Payload(), msg.Id())
			return errors.New("payment provider unavailable")
		}
		fmt.Printf("   second delivery of %q (sequence %s) succeeds\n", msg.Payload(), msg.Id())
		close(done)
		return nil
	})
	must(err)
	must(brokers["stream"].Publish(ctx, "example.payments", []byte("charge 42"), nil))
	select {
	case <-done:
	case <-time.After(timeout):
		log.Fatal("the failed message was not delivered again in time")
	}
	must(sub.Close())
}

// must ends the program on an unexpected error, keeping the example
// focused on the feature rather than on error handling.
func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
