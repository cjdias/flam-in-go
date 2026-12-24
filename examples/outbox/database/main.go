// Command database shows the transactional outbox with the database relay
// driver over SQLite: a message stored with database.Add or
// database.AddJSON in the transaction changing the data of the
// application, so that it is published if, and only if, the transaction
// commits, and the relay, a process of the kennel of the watchdog,
// publishing the stored messages with a broker, in order per topic.
//
// Run it from the root of the repository:
//
//	go run ./examples/outbox/database
//
// It needs no external service: the database is a SQLite file of a
// temporary directory, removed at the end, and the broker is a Redis
// Streams broker over miniredis, started in the process by the "mini"
// redis connection driver.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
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

// Order is a table of the application, written in the same transactions
// as the outbox messages, and the payload of the "orders.created"
// messages, encoded as JSON by database.AddJSON.
type Order struct {
	ID     uint    `gorm:"primaryKey" json:"id"`
	Item   string  `json:"item"`
	Amount float64 `json:"amount"`
}

// received is what the subscriber reports to the demo: the message and
// its decoded order.
type received struct {
	msg   flam.IBrokerMessage
	order Order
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
	//	        broker: events
	//	        poll: 100ms
	//	        batch: 50
	//	        retention: 24h
	cfg := container.Bag{}
	must(cfg.Set(database.DialectConfigPath+".main", container.Bag{
		factory.ConfigFieldDriver: sqlite.Driver,
		sqlite.ConfigFieldPath:    filepath.Join(dir, "app.db"),
		// SQLite serializes the writes: the busy timeout makes a writer
		// wait for the lock rather than fail, and WAL lets the relay read
		// while the application writes.
		sqlite.ConfigFieldParams: container.Bag{"_busy_timeout": 10000, "_journal_mode": "WAL"},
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
		// Every relay names its driver: here the database driver, reading
		// the flam_outbox table, which it creates when created, unless its
		// migrate field is false (see the migrations example).
		factory.ConfigFieldDriver: outboxdatabase.Driver,
		// The connection holding the table, and the broker publishing the
		// messages.
		outboxdatabase.ConfigFieldConnection: "main",
		outboxdatabase.ConfigFieldBroker:     "events",
		// The relay claims up to batch messages at once, claims the next
		// batch at once when the batch was full, and polls every poll
		// otherwise. Unlike the job queues, adding a message wakes no
		// relay: the poll bounds the delay of the publication.
		outboxdatabase.ConfigFieldPoll:  "100ms",
		outboxdatabase.ConfigFieldBatch: 50,
		// The published messages are kept, marked sent, for the retention,
		// then deleted; with delete: true, the relay deletes them once
		// published instead.
		outboxdatabase.ConfigFieldRetention: "24h",
	}))

	a := app.New(cfg)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	// The bundles, in dependency order: the database, the redis broker,
	// the outbox with its database relay driver (the bundle of
	// pkg/flam/outbox/relays registers every relay driver at once), and
	// the watchdog, whose kennel runs the relay.
	for _, b := range []flam.IBundle{
		database.NewBundle(), dbstandard.NewBundle(), sqlite.NewBundle(),
		redis.NewBundle(), mini.NewBundle(), broker.NewBundle(), brokerredis.NewBundle(),
		outbox.NewBundle(), outboxdatabase.NewBundle(),
		watchdog.NewBundle(),
	} {
		must(a.RegisterBundle(b))
	}

	must(a.Boot())
	var (
		kennel flam.IKennel
		conn   flam.IDatabaseConnection
		events flam.IBroker
	)
	must(a.Invoke(func(k flam.IKennel, conns flam.IDatabaseConnectionFactory, brokers flam.IBrokerFactory) (err error) {
		// Taking the kennel creates the relay, as the outbox bundle
		// provides its process to the kennel, and so its table.
		kennel = k
		if conn, err = conns.Get("main"); err != nil {
			return err
		}
		events, err = brokers.Get("events")
		return err
	}))
	must(conn.AutoMigrate(&Order{}))
	fmt.Println("1. the kennel holds the relay process:", kennel.Available())

	// The consumer of the messages: a subscription of the broker,
	// reporting the orders it receives. As the delivery is at least once,
	// a real consumer is idempotent, such as by the order id.
	out := make(chan received, 20)
	sub, err := broker.SubscribeJSON(context.Background(), events, "orders.created",
		func(_ context.Context, msg flam.IBrokerMessage, order Order) error {
			out <- received{msg: msg, order: order}
			return nil
		})
	must(err)
	defer func() { _ = sub.Close() }()
	audit := make(chan flam.IBrokerMessage, 1)
	auditSub, err := events.Subscribe(context.Background(), "audit", func(_ context.Context, msg flam.IBrokerMessage) error {
		audit <- msg
		return nil
	})
	must(err)
	defer func() { _ = auditSub.Close() }()

	go func() {
		demo(conn, out, audit)
		if err := kennel.Close(); err != nil {
			log.Println("kennel close:", err)
		}
	}()
	must(a.Run())

	// The rows of the outbox table, once the relay stopped: the published
	// messages are marked sent, and kept for the retention.
	fmt.Println("6. the rows of the outbox table")
	var rows []outboxdatabase.Row
	must(conn.Order("id").Find(&rows).Error)
	for _, row := range rows {
		fmt.Printf("   message %d on %s: sent %v, payload %s\n", row.ID, row.Topic, row.SentAt != nil, row.Payload)
	}
}

// demo writes the orders and their messages, and waits for the consumer
// to receive them, while the kennel runs the relay.
func demo(conn flam.IDatabaseConnection, out <-chan received, audit <-chan flam.IBrokerMessage) {
	// AddJSON stores the message in the transaction: the order and its
	// message are written together, or not at all. The relay publishes
	// the message once the transaction committed, with its headers.
	fmt.Println("2. creating an order and its message in a transaction")
	must(conn.Transaction(func(tx *gorm.DB) error {
		order := Order{Item: "keyboard", Amount: 49.9}
		if err := tx.Create(&order).Error; err != nil {
			return err
		}
		return outboxdatabase.AddJSON(tx, "orders.created", order, map[string]string{"source": "shop"})
	}))
	r := next(out)
	fmt.Printf("   received order %d (%s) with the header source=%q\n", r.order.ID, r.order.Item, r.msg.Headers()["source"])

	// A transaction rolling back takes its message along: nothing is
	// published. The next message received is the one of the next
	// order.
	fmt.Println("3. a transaction that rolls back, then one that commits")
	err := conn.Transaction(func(tx *gorm.DB) error {
		order := Order{Item: "monitor", Amount: 199}
		if err := tx.Create(&order).Error; err != nil {
			return err
		}
		if err := outboxdatabase.AddJSON(tx, "orders.created", order, nil); err != nil {
			return err
		}
		return errors.New("payment refused") // rolls back the order and its message
	})
	fmt.Println("   the first transaction failed:", err)
	must(conn.Transaction(func(tx *gorm.DB) error {
		order := Order{Item: "mouse", Amount: 19.9}
		if err := tx.Create(&order).Error; err != nil {
			return err
		}
		return outboxdatabase.AddJSON(tx, "orders.created", order, nil)
	}))
	r = next(out)
	fmt.Printf("   received order %d (%s): the monitor was never published\n", r.order.ID, r.order.Item)

	// The messages of a topic are published in the order they were added
	// in, by their id, here five orders of one transaction.
	fmt.Println("4. five orders added in one transaction arrive in order")
	must(conn.Transaction(func(tx *gorm.DB) error {
		for i := range 5 {
			order := Order{Item: fmt.Sprintf("cable #%d", i+1), Amount: 5}
			if err := tx.Create(&order).Error; err != nil {
				return err
			}
			if err := outboxdatabase.AddJSON(tx, "orders.created", order, nil); err != nil {
				return err
			}
		}
		return nil
	}))
	for range 5 {
		r := next(out)
		fmt.Printf("   received %s\n", r.order.Item)
	}

	// Add stores raw bytes, for the payloads that are not JSON. The
	// topic must not be empty: outbox.ErrInvalidTopic.
	fmt.Println("5. Add with raw bytes, and an empty topic")
	must(conn.Transaction(func(tx *gorm.DB) error {
		return outboxdatabase.Add(tx, "audit", []byte("orders exported"), nil)
	}))
	select {
	case msg := <-audit:
		fmt.Printf("   received %q on %s\n", msg.Payload(), msg.Topic())
	case <-time.After(timeout):
		log.Fatal("no audit message received in time")
	}
	err = conn.Transaction(func(tx *gorm.DB) error {
		return outboxdatabase.Add(tx, "", []byte("x"), nil)
	})
	fmt.Println("   the empty topic fails with ErrInvalidTopic:", errors.Is(err, outbox.ErrInvalidTopic))
}

// next waits for the next order the consumer receives.
func next(out <-chan received) received {
	select {
	case r := <-out:
		return r
	case <-time.After(timeout):
		log.Fatal("no message received in time")
		return received{}
	}
}

// must ends the program on an unexpected error, keeping the example
// focused on the feature rather than on error handling.
func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
