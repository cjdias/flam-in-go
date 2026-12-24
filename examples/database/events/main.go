// Command events shows the record events of the database feature: the
// models embedding flam.Record publish an event on each gorm hook, before
// and after their creation, update and deletion, on a pub/sub given to
// the connection or to the store, so that other parts of the program
// react to the changes of the records without the code writing them
// knowing about it.
//
// Run it from the root of the repository:
//
//	go run ./examples/database/events
//
// It needs no external service: the database is a SQLite file in a
// temporary directory, removed when the program ends.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/pubsub"
)

// customer embeds flam.Record, whose hooks publish its events on the
// channels of the default prefix, flam.RecordChannelDefaultPrefix,
// followed by its table name and the suffix of the hook, such as
// "flam.database.record.customers.after_create".
type customer struct {
	flam.Record
	Name string
}

// order embeds flam.Record too, and owns the prefix of the channels of
// its events, so that they are "shop.order.after_create" and the like,
// whatever its table name.
type order struct {
	flam.Record
	CustomerID uint
	Total      int
}

// compile time check that order implements IRecordChannelPrefixer
var _ flam.IRecordChannelPrefixer = order{}

// ChannelPrefix returns the prefix of the channels of the events of the
// orders.
func (order) ChannelPrefix() string {
	return "shop.order"
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the example, so that its deferred cleanups run before main
// exits, even on failure.
func run() error {
	dir, err := os.MkdirTemp("", "flam-example-events-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	// As YAML:
	//
	//	flam:
	//	  database:
	//	    dialects:
	//	      main: {driver: flam.database.dialects.driver.sqlite, path: <dir>/shop.db}
	//	    connections:
	//	      main: {dialect: main}
	a := app.New(container.Bag{
		"flam": container.Bag{
			"database": container.Bag{
				"dialects": container.Bag{
					"main": container.Bag{
						factory.ConfigFieldDriver: sqlite.Driver,
						sqlite.ConfigFieldPath:    filepath.Join(dir, "shop.db"),
					},
				},
				"connections": container.Bag{
					"main": container.Bag{database.ConfigFieldDialect: "main"},
				},
			},
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	for _, b := range []flam.IBundle{database.NewBundle(), standard.NewBundle(), sqlite.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	// The publisher of the record events is an in-process pub/sub of
	// string subscription ids and flam.RecordEvent messages. It is
	// provided to the container, so that the subscribers and the stores
	// share it.
	if err := a.Provide(func() flam.IPubSub[string, flam.RecordEvent] {
		return pubsub.New[string, flam.RecordEvent]()
	}); err != nil {
		return err
	}

	return a.Invoke(func(
		connections flam.IDatabaseConnectionFactory,
		clock flam.IClock,
		events flam.IPubSub[string, flam.RecordEvent],
	) error {
		conn, err := connections.Get("main")
		if err != nil {
			return err
		}
		if err := conn.AutoMigrate(&customer{}, &order{}); err != nil {
			return err
		}

		// The delivery is asynchronous: each subscription has its own
		// goroutine and queue. The handlers below forward what they
		// receive to a channel, which the example reads to print the
		// events in the order they come.
		received := make(chan string, 64)

		// A subscription of every event of the customers, "*" matching
		// one segment of a channel.
		if err := events.Subscribe("customers", flam.RecordChannelDefaultPrefix+".customers.*",
			func(_ context.Context, channel string, event flam.RecordEvent) error {
				// Record is the record the hook was called on, as a
				// value of its type.
				c := event.Record.(customer)
				received <- fmt.Sprintf("%s: customer %d %q", channel, c.Id, c.Name)
				return nil
			}, nil); err != nil {
			return err
		}

		// A subscription of the orders created only, as a service sending
		// a confirmation would subscribe. The event also holds the gorm
		// statement, Tx, to read its context, such as the trace of the
		// request, rather than to run statements.
		if err := events.Subscribe("confirmations", "shop.order"+flam.RecordChannelAfterCreate,
			func(_ context.Context, channel string, event flam.RecordEvent) error {
				o := event.Record.(order)
				received <- fmt.Sprintf("%s: confirm order %d of %d to customer %d (table %s)",
					channel, o.Id, o.Total, o.CustomerID, event.Tx.Statement.Table)
				return nil
			}, nil); err != nil {
			return err
		}

		// expect prints the next n events, failing when they do not come
		// within a second.
		expect := func(n int) error {
			for range n {
				select {
				case line := <-received:
					fmt.Println("  ", line)
				case <-time.After(time.Second):
					return errors.New("an expected event did not come")
				}
			}
			return nil
		}

		// WithPublisher returns the connection publishing the events of
		// the records it writes; the connection itself, shared by every
		// consumer, is left as it is, publishing none.
		publishing := conn.WithPublisher(events)
		ctx := context.Background()

		fmt.Println("1. Creating a customer publishes its before and after save and create events:")
		ann := &customer{Name: "ann"}
		// The publisher travels in the context of the statements of the
		// connection.
		if err := publishing.Create(ann).Error; err != nil {
			return err
		}
		if err := expect(4); err != nil {
			return err
		}

		// WithContext on the publishing connection keeps its publisher,
		// adding it to the context given, such as the context of a
		// request, unless that context holds a publisher of its own at
		// flam.ContextPublisherKey. The WithContext method of the gorm.DB
		// values chained from the connection replaces the statement
		// context instead, and so drops the publisher: call WithContext
		// on the connection first, as here, never after Where, Model and
		// the like.
		fmt.Println("2. Updating it with the context of a request publishes its save and update events:")
		if err := publishing.WithContext(ctx).Model(ann).Update("name", "Ann").Error; err != nil {
			return err
		}
		if err := expect(4); err != nil {
			return err
		}

		// A store given the publisher publishes the events of the records
		// written through it, as the record helpers do.
		store, err := database.NewStore(conn, clock, events)
		if err != nil {
			return err
		}
		fmt.Println("3. Creating an order through a store publishes its creation, which only one subscriber wants:")
		if err := database.Create(ctx, store, &order{CustomerID: ann.Id, Total: 42}); err != nil {
			return err
		}
		if err := expect(1); err != nil {
			return err
		}

		fmt.Println("4. Deleting the customer publishes its delete events:")
		if err := database.Remove(ctx, store, ann, false); err != nil {
			return err
		}
		if err := expect(2); err != nil {
			return err
		}

		// The connection without publisher publishes nothing.
		fmt.Println("5. The connection without publisher publishes nothing:")
		if err := conn.Create(&customer{Name: "bob"}).Error; err != nil {
			return err
		}
		select {
		case line := <-received:
			return fmt.Errorf("unexpected event %s", line)
		case <-time.After(100 * time.Millisecond):
			fmt.Println("   no event within 100ms")
		}

		// A hook failing to publish its event fails the statement, which
		// is rolled back: a change is never stored without its events.
		fmt.Println("6. A hook failing to publish fails the statement:")
		if err := events.Close(); err != nil {
			return err
		}
		if err := publishing.Create(&customer{Name: "carl"}).Error; err != nil {
			fmt.Println("   the creation failed:", err)
		}
		var count int64
		if err := conn.Model(&customer{}).Where("name = ?", "carl").Count(&count).Error; err != nil {
			return err
		}
		fmt.Println("   customers named carl stored:", count)
		return nil
	})
}
