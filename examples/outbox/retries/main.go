// Command retries shows how the database outbox relay handles a broker
// refusing messages: a refused message is published again after a backoff
// doubled at each attempt, forever, its attempts and last error kept in
// the table, and it holds back the later messages of its topic, so that
// the order of the topic holds, while the other topics go on.
//
// Run it from the root of the repository:
//
//	go run ./examples/outbox/retries
//
// It needs no external service: the database is a SQLite file of a
// temporary directory, removed at the end, and the broker is a Redis
// Streams broker over miniredis, started in the process by the "mini"
// redis connection driver, wrapped by a broker refusing the first
// publications of a topic, as a broker that is down would.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/broker"
	brokerredis "github.com/cjdias/flam-in-go/pkg/flam/broker/brokers/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	dbstandard "github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/outbox"
	outboxdatabase "github.com/cjdias/flam-in-go/pkg/flam/outbox/relays/database"
	"github.com/cjdias/flam-in-go/pkg/flam/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections/mini"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// timeout bounds every wait of the example, so that a broken run fails
// rather than hanging.
const timeout = 10 * time.Second

// flakyBroker is a flam.IBroker wrapping a real one, refusing the first
// publications of a topic. It is stored in the broker factory under the
// id "flaky", for the relay to publish with it.
type flakyBroker struct {
	flam.IBroker

	topic string // the topic whose publications are refused
	mu    sync.Mutex
	fails int // the publications left to refuse
}

// Id returns the id the broker is stored under in the factory.
func (b *flakyBroker) Id() string { return "flaky" }

// Close does nothing: the wrapped broker belongs to the factory, which
// closes it.
func (b *flakyBroker) Close() error { return nil }

// Publish refuses the publications of the topic while it has failures
// left, and publishes the others with the wrapped broker.
func (b *flakyBroker) Publish(ctx context.Context, topic string, payload []byte, headers map[string]string) error {
	b.mu.Lock()
	refuse := topic == b.topic && b.fails > 0
	if refuse {
		b.fails--
	}
	b.mu.Unlock()
	if refuse {
		return errors.New("broker unavailable")
	}
	return b.IBroker.Publish(ctx, topic, payload, headers)
}

func main() {
	dir, err := os.MkdirTemp("", "flam-example-outbox-")
	must(err)
	defer func() { _ = os.RemoveAll(dir) }()

	// The configuration of the example. In YAML:
	//
	//	flam:
	//	  database:
	//	    dialects:
	//	      main: {driver: flam.database.dialects.driver.sqlite, path: /tmp/.../app.db, params: {_busy_timeout: 10000}}
	//	    connections:
	//	      main: {dialect: main}
	//	  redis:
	//	    connections:
	//	      default: {driver: flam.redis.connections.driver.mini}
	//	  broker:
	//	    brokers:
	//	      events: {driver: flam.broker.brokers.driver.redis, mode: streams, start: all, block: 100ms}
	//	  outbox:
	//	    relays:
	//	      main:
	//	        driver: flam.outbox.relays.driver.database
	//	        connection: main
	//	        broker: flaky
	//	        poll: 50ms
	//	        backoff: 200ms
	//	        max_backoff: 5s
	cfg := container.Bag{}
	must(cfg.Set(database.DialectConfigPath+".main", container.Bag{
		factory.ConfigFieldDriver: sqlite.Driver,
		sqlite.ConfigFieldPath:    filepath.Join(dir, "app.db"),
		sqlite.ConfigFieldParams:  container.Bag{"_busy_timeout": 10000, "_journal_mode": "WAL"},
	}))
	must(cfg.Set(database.ConnectionConfigPath+".main", container.Bag{database.ConfigFieldDialect: "main"}))
	must(cfg.Set(redis.ConnectionConfigPath+".default", container.Bag{factory.ConfigFieldDriver: mini.Driver}))
	must(cfg.Set(broker.BrokerConfigPath+".events", container.Bag{
		factory.ConfigFieldDriver:    brokerredis.Driver,
		brokerredis.ConfigFieldMode:  brokerredis.ModeStreams,
		brokerredis.ConfigFieldStart: brokerredis.StartAll,
		brokerredis.ConfigFieldBlock: "100ms",
	}))
	must(cfg.Set(outbox.RelayConfigPath+".main", container.Bag{
		factory.ConfigFieldDriver:            outboxdatabase.Driver,
		outboxdatabase.ConfigFieldConnection: "main",
		// The broker "flaky" has no configuration: the example stores it in
		// the broker factory before the relay is created.
		outboxdatabase.ConfigFieldBroker: "flaky",
		outboxdatabase.ConfigFieldPoll:   "50ms",
		// A refused message is published again after the backoff, doubled
		// at each attempt (200ms, 400ms, 800ms...) up to max_backoff,
		// with no limit of attempts: an outbox message is never dropped.
		// The defaults are 1s and 1m.
		outboxdatabase.ConfigFieldBackoff:    "200ms",
		outboxdatabase.ConfigFieldMaxBackoff: "5s",
	}))

	a := app.New(cfg)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	for _, b := range []flam.IBundle{
		database.NewBundle(), dbstandard.NewBundle(), sqlite.NewBundle(),
		redis.NewBundle(), mini.NewBundle(), broker.NewBundle(), brokerredis.NewBundle(),
		outbox.NewBundle(), outboxdatabase.NewBundle(),
		watchdog.NewBundle(),
	} {
		must(a.RegisterBundle(b))
	}
	must(a.Boot())

	// Store the flaky broker, wrapping the broker "events", in the broker
	// factory, before taking the kennel, which creates the relay. It
	// refuses the first three publications of the topic "payments".
	var events flam.IBroker
	must(a.Invoke(func(brokers flam.IBrokerFactory) (err error) {
		if events, err = brokers.Get("events"); err != nil {
			return err
		}
		return brokers.Store("flaky", &flakyBroker{IBroker: events, topic: "payments", fails: 3})
	}))
	var (
		kennel flam.IKennel
		conn   flam.IDatabaseConnection
	)
	must(a.Invoke(func(k flam.IKennel, conns flam.IDatabaseConnectionFactory) (err error) {
		kennel = k
		conn, err = conns.Get("main")
		return err
	}))

	// The consumer reports the messages of both topics, with the time
	// they arrive at.
	start := time.Now()
	received := make(chan string, 10)
	for _, topic := range []string{"payments", "emails"} {
		sub, err := events.Subscribe(context.Background(), topic, func(_ context.Context, msg flam.IBrokerMessage) error {
			received <- fmt.Sprintf("[%5s] received %q on %s", time.Since(start).Round(10*time.Millisecond), msg.Payload(), msg.Topic())
			return nil
		})
		must(err)
		defer func() { _ = sub.Close() }()
	}

	go func() {
		// Two payments and two emails, in one transaction: the first
		// payment is refused three times, holding the second one back,
		// while the emails are published at once.
		fmt.Println("1. adding two payments and two emails; the broker refuses the first three payment publications")
		must(conn.Transaction(func(tx *gorm.DB) error {
			for _, m := range []struct{ topic, payload string }{
				{"payments", "payment #1"}, {"emails", "email #1"}, {"payments", "payment #2"}, {"emails", "email #2"},
			} {
				if err := outboxdatabase.Add(tx, m.topic, []byte(m.payload), nil); err != nil {
					return err
				}
			}
			return nil
		}))
		for range 4 {
			select {
			case line := <-received:
				fmt.Println("  ", line)
			case <-time.After(timeout):
				log.Fatal("the messages were not published in time")
			}
		}
		if err := kennel.Close(); err != nil {
			log.Println("kennel close:", err)
		}
	}()
	must(a.Run())

	// The failed attempts of a message, and the error of the last one,
	// stay in its row, such as for an alert on the messages stuck.
	fmt.Println("2. the rows of the outbox table")
	var rows []outboxdatabase.Row
	must(conn.Order("id").Find(&rows).Error)
	for _, row := range rows {
		fmt.Printf("   message %d (%s): sent %v after %d failed attempts", row.ID, row.Payload, row.SentAt != nil, row.Attempts)
		if row.LastError != "" {
			fmt.Printf(", last error: %s", row.LastError)
		}
		fmt.Println()
	}
}

// must ends the program on an unexpected error, keeping the example
// focused on the feature rather than on error handling.
func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
