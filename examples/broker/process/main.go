// Command process shows a long-lived broker consumer run as a process of
// the kennel of the watchdog: broker.NewProcess subscribes a handler while
// the application runs, subscribing again after a growing wait whenever its
// subscription fails, and stops with the application.
//
// Run it from the root of the repository:
//
//	go run ./examples/broker/process
//
// It needs no external service: the broker is a Redis Streams broker over
// miniredis, started in the process by the "mini" redis connection driver.
// The example publishes a few messages, waits for the consumer to handle
// them, then closes the kennel, which ends the run of the application, as
// an interrupt or a SIGTERM signal does in a real program.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/broker"
	brokerredis "github.com/cjdias/flam-in-go/pkg/flam/broker/brokers/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections/mini"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// timeout bounds every wait of the example, so that a broken run fails
// rather than hanging.
const timeout = 5 * time.Second

// Notification is the typed message the consumer handles.
type Notification struct {
	User string `json:"user"`
	Text string `json:"text"`
}

// handled is the channel the consumer reports each notification on, so
// that the main goroutine knows when the demo is done. A real consumer
// would send an email or update a projection instead.
type handled chan Notification

// newConsumer is the provider of the consumer process, registered in the
// watchdog.ProcessGroup container group: the kennel of the watchdog bundle
// collects every process of that group when it is created, and runs them
// when the application runs.
//
// broker.NewProcess takes an id, unique in the kennel, the broker, the
// topic and the handler. Its options give it the clock of the
// application, to time its waits, and the logger, to report a failed
// subscription before subscribing again.
func newConsumer(brokers flam.IBrokerFactory, clock flam.IClock, logger flam.ILogger, out handled) (flam.IWatchdogProcess, error) {
	b, err := brokers.Get("events")
	if err != nil {
		return nil, err
	}
	// The handler decodes the JSON payload itself, as NewProcess takes a
	// plain flam.BrokerHandler. A payload that cannot be decoded would
	// fail again on every delivery, so that the handler drops it,
	// returning nil to acknowledge it, rather than returning an error
	// that would make the broker deliver it again and again.
	handler := func(_ context.Context, msg flam.IBrokerMessage) error {
		var n Notification
		if err := json.Unmarshal(msg.Payload(), &n); err != nil {
			fmt.Println("   dropping a message that is no notification:", err)
			return nil
		}
		out <- n
		return nil
	}
	return broker.NewProcess("notifier", b, "notifications", handler,
		broker.WithClock(clock),
		broker.WithLogger(logger),
		// After a failed subscription, wait 500ms, then 1s, 2s... up to
		// 10s, before subscribing again. The defaults are 1s and 30s.
		broker.WithBackoff(500*time.Millisecond, 10*time.Second))
}

func main() {
	// The configuration of the example:
	//
	//	flam:
	//	  redis:
	//	    connections:
	//	      default: {driver: flam.redis.connections.driver.mini}
	//	  broker:
	//	    brokers:
	//	      events: {driver: flam.broker.brokers.driver.redis, mode: streams, start: all, block: 100ms}
	//	  watchdog:
	//	    processes:
	//	      notifier: {active: true}
	//
	// The streams mode keeps the messages published before the consumer
	// subscribes (start: all), so that the example need not wait for the
	// subscription to be in place before publishing. The watchdog entry
	// of the process is optional: a process is active unless configured
	// otherwise.
	cfg := container.Bag{}
	must(cfg.Set(redis.ConnectionConfigPath+".default", container.Bag{factory.ConfigFieldDriver: mini.Driver}))
	must(cfg.Set(broker.BrokerConfigPath+".events", container.Bag{
		factory.ConfigFieldDriver:    brokerredis.Driver,
		brokerredis.ConfigFieldMode:  brokerredis.ModeStreams,
		brokerredis.ConfigFieldStart: brokerredis.StartAll,
		brokerredis.ConfigFieldBlock: "100ms",
	}))
	must(cfg.Set(watchdog.ProcessConfigPath+".notifier", container.Bag{watchdog.ConfigFieldActive: true}))

	a := app.New(cfg)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The watchdog bundle provides the kennel, and runs it when the
	// application runs: its Run blocks until every process ended.
	for _, b := range []flam.IBundle{
		redis.NewBundle(), mini.NewBundle(), broker.NewBundle(), brokerredis.NewBundle(), watchdog.NewBundle(),
	} {
		must(a.RegisterBundle(b))
	}

	// The channel of the handled notifications, and the consumer process,
	// in the process group of the watchdog.
	out := make(handled, 10)
	must(a.Provide(func() handled { return out }))
	must(a.Provide(newConsumer, dig.Group(watchdog.ProcessGroup)))

	// Boot, then take what the demo goroutine needs from the container
	// before running: the application must not be used from another
	// goroutine while it runs.
	must(a.Boot())
	var kennel flam.IKennel
	var events flam.IBroker
	must(a.Invoke(func(k flam.IKennel, brokers flam.IBrokerFactory) (err error) {
		kennel = k
		events, err = brokers.Get("events")
		return err
	}))
	fmt.Println("1. the kennel holds the processes", kennel.Available())

	// The demo runs in a goroutine, as the run of the application blocks
	// the main one until the kennel closes.
	fmt.Println("2. running the application, which runs the kennel")
	go func() {
		ctx := context.Background()
		fmt.Println("3. publishing three notifications")
		for i, text := range []string{"welcome", "your order shipped", "your order arrived"} {
			must(broker.PublishJSON(ctx, events, "notifications", Notification{User: fmt.Sprint("user-", i+1), Text: text}, nil))
		}
		for range 3 {
			select {
			case n := <-out:
				fmt.Printf("   the notifier handled %+v\n", n)
			case <-time.After(timeout):
				log.Fatal("the notifier did not handle the notifications in time")
			}
		}
		p, _ := kennel.Process("notifier")
		fmt.Println("4. closing the kennel; the notifier runs:", p.IsRunning())
		// Closing the kennel cancels the context of the processes and
		// closes them: the notifier closes its subscription, and the run
		// of the application returns.
		if err := kennel.Close(); err != nil {
			log.Println("kennel close:", err)
		}
	}()

	must(a.Run())
	fmt.Println("5. the run returned: every process ended")
}

// must ends the program on an unexpected error, keeping the example
// focused on the feature rather than on error handling.
func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
