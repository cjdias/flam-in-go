// Command migrations shows the production wiring of the database outbox:
// the outbox table created by a migration of the migration feature, at
// boot, rather than by the relay, the messages added by the application
// before any relay runs, published once the relay runs, and the relay
// deleting the messages it published rather than keeping them.
//
// Run it from the root of the repository:
//
//	go run ./examples/outbox/migrations
//
// It needs no external service: the database is a SQLite file of a
// temporary directory, removed at the end, and the broker is a Redis
// Streams broker over miniredis, started in the process by the "mini"
// redis connection driver.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"go.uber.org/dig"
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
	"github.com/cjdias/flam-in-go/pkg/flam/migration"
	"github.com/cjdias/flam-in-go/pkg/flam/outbox"
	outboxdatabase "github.com/cjdias/flam-in-go/pkg/flam/outbox/relays/database"
	"github.com/cjdias/flam-in-go/pkg/flam/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections/mini"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// timeout bounds every wait of the example, so that a broken run fails
// rather than hanging.
const timeout = 10 * time.Second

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
	//	  migration:
	//	    boot: true
	//	    migrators:
	//	      main: {connection: main}
	//	  redis:
	//	    connections:
	//	      default: {driver: flam.redis.connections.driver.mini}
	//	  broker:
	//	    brokers:
	//	      events: {driver: flam.broker.brokers.driver.redis, mode: streams, start: all, block: 100ms}
	//	  outbox:
	//	    defaults:
	//	      relays:
	//	        database: {connection: main, broker: events}
	//	    relays:
	//	      main: {driver: flam.outbox.relays.driver.database, migrate: false, delete: true, poll: 100ms}
	cfg := container.Bag{}
	must(cfg.Set(database.DialectConfigPath+".main", container.Bag{
		factory.ConfigFieldDriver: sqlite.Driver,
		sqlite.ConfigFieldPath:    filepath.Join(dir, "app.db"),
		sqlite.ConfigFieldParams:  container.Bag{"_busy_timeout": 10000, "_journal_mode": "WAL"},
	}))
	must(cfg.Set(database.ConnectionConfigPath+".main", container.Bag{database.ConfigFieldDialect: "main"}))

	// The migration feature applies, when the application boots, the
	// pending migrations of the migrator "main", which records them in
	// its __migrations table, so that each one is applied once.
	must(cfg.Set(migration.BootConfigPath, true))
	must(cfg.Set(migration.MigratorConfigPath+".main", container.Bag{migration.ConfigFieldConnection: "main"}))

	must(cfg.Set(redis.ConnectionConfigPath+".default", container.Bag{factory.ConfigFieldDriver: mini.Driver}))
	must(cfg.Set(broker.BrokerConfigPath+".events", container.Bag{
		factory.ConfigFieldDriver:    brokerredis.Driver,
		brokerredis.ConfigFieldMode:  brokerredis.ModeStreams,
		brokerredis.ConfigFieldStart: brokerredis.StartAll,
		brokerredis.ConfigFieldBlock: "100ms",
	}))

	// The defaults of the database relays: the relays leaving the fields
	// out use the connection "main" and the broker "events".
	must(cfg.Set(outboxdatabase.DefaultConnectionConfigPath, "main"))
	must(cfg.Set(outboxdatabase.DefaultBrokerConfigPath, "events"))
	must(cfg.Set(outbox.RelayConfigPath+".main", container.Bag{
		factory.ConfigFieldDriver: outboxdatabase.Driver,
		// The relay leaves the schema alone: the migration creates the
		// table, as when the application user may not alter the schema.
		outboxdatabase.ConfigFieldMigrate: false,
		// The relay deletes the messages it published, rather than
		// marking them sent and keeping them for the retention.
		outboxdatabase.ConfigFieldDelete: true,
		outboxdatabase.ConfigFieldPoll:   "100ms",
	}))

	a := app.New(cfg)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	for _, b := range []flam.IBundle{
		database.NewBundle(), dbstandard.NewBundle(), sqlite.NewBundle(), migration.NewBundle(),
		redis.NewBundle(), mini.NewBundle(), broker.NewBundle(), brokerredis.NewBundle(),
		outbox.NewBundle(), outboxdatabase.NewBundle(),
		watchdog.NewBundle(),
	} {
		must(a.RegisterBundle(b))
	}

	// The migration creating the flam_outbox table, of the id
	// "001_outbox", in the group "main" of the migrator "main", provided
	// in the migration group. outboxdatabase.Migrate does the same for
	// the applications creating their schema otherwise.
	must(a.Provide(func() flam.IMigration {
		return outboxdatabase.NewMigration("001_outbox", "main")
	}, dig.Group(migration.MigrationGroup)))

	// Boot applies the migration.
	must(a.Boot())
	var (
		kennel flam.IKennel
		conn   flam.IDatabaseConnection
		events flam.IBroker
	)
	must(a.Invoke(func(k flam.IKennel, conns flam.IDatabaseConnectionFactory, brokers flam.IBrokerFactory) (err error) {
		kennel = k
		if conn, err = conns.Get("main"); err != nil {
			return err
		}
		events, err = brokers.Get("events")
		return err
	}))
	fmt.Println("1. the migration created the outbox table:", conn.Migrator().HasTable(outboxdatabase.Table))

	// The application adds messages whether or not a relay runs, such as
	// in a web process while the relays run in a worker process: they
	// wait in the table.
	fmt.Println("2. adding three messages while no relay runs")
	must(conn.Transaction(func(tx *gorm.DB) error {
		for _, payload := range []string{"user 1 signed up", "user 2 signed up"} {
			if err := outboxdatabase.Add(tx, "users.created", []byte(payload), nil); err != nil {
				return err
			}
		}
		return outboxdatabase.AddJSON(tx, "stats", map[string]int{"users": 2}, nil)
	}))
	fmt.Println("   unsent messages in the table:", count(conn))

	received := make(chan flam.IBrokerMessage, 10)
	for _, topic := range []string{"users.created", "stats"} {
		sub, err := events.Subscribe(context.Background(), topic, func(_ context.Context, msg flam.IBrokerMessage) error {
			received <- msg
			return nil
		})
		must(err)
		defer func() { _ = sub.Close() }()
	}

	fmt.Println("3. running the application: the relay publishes them")
	go func() {
		for range 3 {
			select {
			case msg := <-received:
				fmt.Printf("   received %q on %s\n", msg.Payload(), msg.Topic())
			case <-time.After(timeout):
				log.Fatal("the messages were not published in time")
			}
		}
		// The relay completes the batch under way when it stops, deleting
		// the messages it published.
		if err := kennel.Close(); err != nil {
			log.Println("kennel close:", err)
		}
	}()
	must(a.Run())
	fmt.Println("4. the relay deleted the published messages; messages left:", count(conn))
}

// count returns the number of messages of the outbox table.
func count(conn flam.IDatabaseConnection) int64 {
	var n int64
	must(conn.Model(&outboxdatabase.Row{}).Count(&n).Error)
	return n
}

// must ends the program on an unexpected error, keeping the example
// focused on the feature rather than on error handling.
func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
