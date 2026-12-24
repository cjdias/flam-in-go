// Command kafka shows the Kafka broker driver: messages published in
// batches by a writer, read by consumer groups, each group receiving every
// message, in the order of its partition, at least once, a message whose
// handler fails being handled again before the ones after it.
//
// Run it from the root of the repository, against a Kafka cluster whose
// bootstrap address is given by FLAM_EXAMPLE_KAFKA_BROKERS (a comma
// separated list of host:port):
//
//	docker run --rm -p 9092:9092 apache/kafka
//	FLAM_EXAMPLE_KAFKA_BROKERS=127.0.0.1:9092 go run ./examples/broker/kafka
//
// Without FLAM_EXAMPLE_KAFKA_BROKERS, it prints how to run it and exits.
// It publishes on a new topic at each run, named after the time, created
// by the first publication, so that the cluster must allow the creation of
// topics, as the image above does.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/broker"
	brokerkafka "github.com/cjdias/flam-in-go/pkg/flam/broker/brokers/kafka"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// brokersEnv is the environment variable holding the bootstrap addresses
// of the Kafka cluster.
const brokersEnv = "FLAM_EXAMPLE_KAFKA_BROKERS"

// timeout bounds every wait of the example. Joining a consumer group takes
// Kafka a few seconds, hence a longer bound than the other examples.
const timeout = 30 * time.Second

// received is what the handlers of the example report to the main
// goroutine: the name of the subscriber and the message it got.
type received struct {
	subscriber string
	msg        flam.IBrokerMessage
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
	addresses := os.Getenv(brokersEnv)
	if addresses == "" {
		fmt.Println("this example needs a Kafka cluster; run it with:")
		fmt.Println("  docker run --rm -p 9092:9092 apache/kafka")
		fmt.Println("  " + brokersEnv + "=127.0.0.1:9092 go run ./examples/broker/kafka")
		return
	}
	bootstrap := []any{}
	for _, address := range strings.Split(addresses, ",") {
		bootstrap = append(bootstrap, strings.TrimSpace(address))
	}

	// The configuration of the example: two brokers of the kafka driver,
	// of two consumer groups. In YAML, the broker "billing" reads:
	//
	//	flam:
	//	  broker:
	//	    brokers:
	//	      billing:
	//	        driver: flam.broker.brokers.driver.kafka
	//	        brokers: ["127.0.0.1:9092"]
	//	        group_id: billing
	//	        required_acks: all
	//	        batch_timeout: 10ms
	//	        auto_create_topic: true
	//	        start_offset: first
	//	        max_wait: 500ms
	//	        retry_backoff: 200ms
	kafkaBroker := func(group string) container.Bag {
		return container.Bag{
			factory.ConfigFieldDriver: brokerkafka.Driver,
			// The bootstrap brokers of the cluster.
			brokerkafka.ConfigFieldBrokers: bootstrap,
			// The consumer group of the subscriptions: every group receives
			// every message, the subscriptions of a group sharing them by
			// partition. It defaults to the broker id.
			brokerkafka.ConfigFieldGroupID: group,
			// The writer: Publish waits for every in-sync replica to have
			// the message ("all", the default), and a batch waits 10ms for
			// more messages before being written.
			brokerkafka.ConfigFieldRequiredAcks: brokerkafka.AcksAll,
			brokerkafka.ConfigFieldBatchTimeout: "10ms",
			// Publishing on a missing topic creates it, as the cluster
			// allows. The cluster refuses the writes to a topic it is
			// still creating with "Unknown Topic Or Partition", until the
			// partitions of the topic get their leader: Publish then
			// writes the message again, after a backoff doubling from
			// 100ms up to retry_backoff, up to max_attempts times (10
			// unless set), so that the first publication on a new topic
			// succeeds without a retry loop of the caller. A real
			// application usually creates its topics beforehand anyway.
			brokerkafka.ConfigFieldAutoCreateTopic: true,
			// The readers: a new group starts from the first offset of the
			// topic, rather than the last, so that it does not miss the
			// messages published before it joined, which it does in the
			// background.
			brokerkafka.ConfigFieldStartOffset: brokerkafka.OffsetFirst,
			brokerkafka.ConfigFieldMaxWait:     "500ms",
			// A message whose handler fails is handled again after this
			// wait, holding back the messages after it in its partition;
			// it also bounds the backoff of the writes to a topic being
			// created, above.
			brokerkafka.ConfigFieldRetryBackoff: "200ms",
		}
	}
	cfg := container.Bag{}
	must(cfg.Set(broker.BrokerConfigPath+".billing", kafkaBroker("billing")))
	must(cfg.Set(broker.BrokerConfigPath+".shipping", kafkaBroker("shipping")))

	a := app.New(cfg)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	// The kafka driver needs no connection bundle: each broker owns its
	// writer, and each subscription its reader.
	for _, b := range []flam.IBundle{broker.NewBundle(), brokerkafka.NewBundle()} {
		must(a.RegisterBundle(b))
	}
	must(a.Boot())

	var billing, shipping flam.IBroker
	must(a.Invoke(func(f flam.IBrokerFactory) (err error) {
		if billing, err = f.Get("billing"); err != nil {
			return err
		}
		shipping, err = f.Get("shipping")
		return err
	}))
	ctx := context.Background()
	topic := fmt.Sprintf("flam-example-orders-%d", time.Now().UnixNano())

	fmt.Println("1. billing broadcasts:", billing.(flam.IBrokerBroadcaster).Broadcasts())

	// The messages carry their key in the brokerkafka.HeaderKey header:
	// the messages of a key go to the same partition (balancer "hash",
	// the default), and so keep their order. The first one creates the
	// topic, Publish waiting for the cluster to accept it.
	fmt.Println("2. publishing three messages of the key \"customer-7\" on", topic)
	for i := range 3 {
		must(billing.Publish(ctx, topic, fmt.Appendf(nil, "order #%d", i+1),
			map[string]string{brokerkafka.HeaderKey: "customer-7", "source": "example"}))
	}

	// The billing handler fails on its first call: the message is handled
	// again after retry_backoff, before the messages after it, so that
	// the order of the partition holds. Its offset is committed only once
	// handled. The shipping group receives every message too.
	fmt.Println("3. one subscription per group; billing fails once on the first message")
	billingCh := make(chan received, 10)
	shippingCh := make(chan received, 10)
	var failed atomic.Bool
	_, err := billing.Subscribe(ctx, topic, func(_ context.Context, msg flam.IBrokerMessage) error {
		if failed.CompareAndSwap(false, true) {
			fmt.Printf("   billing fails on %q, which will be handled again\n", msg.Payload())
			return errors.New("ledger unavailable")
		}
		billingCh <- received{subscriber: "billing", msg: msg}
		return nil
	})
	must(err)
	_, err = shipping.Subscribe(ctx, topic, func(_ context.Context, msg flam.IBrokerMessage) error {
		shippingCh <- received{subscriber: "shipping", msg: msg}
		return nil
	})
	must(err)
	for _, ch := range []chan received{billingCh, shippingCh} {
		for range 3 {
			r := next(ch)
			// The id of a Kafka message is its partition and offset.
			fmt.Printf("   %s received %q, id %s, key %q\n",
				r.subscriber, r.msg.Payload(), r.msg.Id(), r.msg.Headers()[brokerkafka.HeaderKey])
		}
	}
}

// must ends the program on an unexpected error, keeping the example
// focused on the feature rather than on error handling.
func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
