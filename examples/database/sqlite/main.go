// Command sqlite shows the basics of the database feature: configuring
// SQLite dialects, gorm configurations and connections, taking the
// connections from their factory, and reading and writing rows with gorm
// through them.
//
// Run it from the root of the repository:
//
//	go run ./examples/database/sqlite
//
// It needs no external service: the databases are SQLite files in a
// temporary directory, removed when the program ends. The SQLite driver
// needs cgo, as the gorm SQLite driver is built on mattn/go-sqlite3.
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/pkg/flam/database/configs"
	"github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// product is the model of the example, a plain gorm model: its table,
// "products", is created by AutoMigrate from its fields.
//
// It embeds flam.Record, the base model of flam, holding the primary key
// Id and the CreatedAt and UpdatedAt timestamps gorm fills on its own.
// flam.Record also publishes an event on each gorm hook when the
// connection has a publisher, as the events example shows; without one,
// as here, its hooks do nothing.
type product struct {
	flam.Record

	// Code is unique: the uniqueIndex tag makes AutoMigrate create a
	// unique index on it, so that storing a code twice fails.
	Code  string `gorm:"uniqueIndex"`
	Price uint
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the example, so that its deferred cleanups, closing the
// application and removing the temporary directory, run before main
// exits, even on failure.
func run() error {
	// The databases are files of a temporary directory, removed at the
	// end, so that each run starts from empty databases.
	dir, err := os.MkdirTemp("", "flam-example-database-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	// The configuration describes three kinds of resources, each kept in
	// a factory of its own under an id:
	//   - the dialects, at database.DialectConfigPath: where a database
	//     is and which driver reaches it;
	//   - the gorm configurations, at database.ConfigConfigPath: how gorm
	//     behaves, such as its logger;
	//   - the connections, at database.ConnectionConfigPath: a dialect
	//     and a gorm configuration, named by their ids, opened together.
	//
	// It is the equivalent of the YAML:
	//
	//	flam:
	//	  database:
	//	    dialects:
	//	      main:
	//	        driver: flam.database.dialects.driver.sqlite
	//	        path: <dir>/main.db
	//	        params: {_foreign_keys: "on", _busy_timeout: "5000"}
	//	      audit:
	//	        driver: flam.database.dialects.driver.sqlite
	//	        path: <dir>/audit.db
	//	      missing:
	//	        driver: flam.database.dialects.driver.sqlite
	//	        path: <dir>/no/such/dir/missing.db
	//	    configs:
	//	      verbose:
	//	        driver: flam.database.configs.driver.standard
	//	        logger: {type: default, level: info, colorful: false}
	//	    connections:
	//	      main: {dialect: main}
	//	      audit: {dialect: audit, config: verbose}
	//	      broken: {dialect: missing}
	a := app.New(container.Bag{
		"flam": container.Bag{
			"database": container.Bag{
				"dialects": container.Bag{
					"main": container.Bag{
						// factory.ConfigFieldDriver names the driver
						// creating the resource: here the SQLite dialect
						// driver, registered by the dialects bundle.
						factory.ConfigFieldDriver: sqlite.Driver,
						// The path of the database file, created when
						// missing. The default, ":memory:", gives each
						// connection of the pool an empty database of
						// its own, rarely what is wanted.
						sqlite.ConfigFieldPath: filepath.Join(dir, "main.db"),
						// The parameters of the connection string of the
						// driver: foreign keys enforced, and a wait of up
						// to 5s on a locked database rather than failing
						// at once.
						sqlite.ConfigFieldParams: container.Bag{
							"_foreign_keys": "on",
							"_busy_timeout": "5000",
						},
					},
					"audit": container.Bag{
						factory.ConfigFieldDriver: sqlite.Driver,
						sqlite.ConfigFieldPath:    filepath.Join(dir, "audit.db"),
					},
					// A dialect whose directory does not exist: the
					// connection over it fails to open, as step 6 shows.
					"missing": container.Bag{
						factory.ConfigFieldDriver: sqlite.Driver,
						sqlite.ConfigFieldPath:    filepath.Join(dir, "no", "such", "dir", "missing.db"),
					},
				},
				"configs": container.Bag{
					// A gorm configuration logging every statement. The
					// standard driver reads each gorm.Config field from a
					// snake case field; the missing ones keep the gorm
					// defaults. The configs bundle also configures the
					// configuration of id standard.Id, logging nothing,
					// the default of the connections naming none.
					"verbose": container.Bag{
						factory.ConfigFieldDriver: standard.Driver,
						standard.ConfigFieldLogger: container.Bag{
							"type":     standard.LoggerDefault, // to the standard output
							"level":    "info",                 // every statement
							"colorful": false,
						},
					},
				},
				"connections": container.Bag{
					// The connection driver may be left out: the database
					// bundle creates the connections of no driver, or of
					// the database.Driver driver.
					"main": container.Bag{
						database.ConfigFieldDialect: "main",
					},
					"audit": container.Bag{
						database.ConfigFieldDialect: "audit",
						database.ConfigFieldConfig:  "verbose",
					},
					"broken": container.Bag{
						database.ConfigFieldDialect: "missing",
					},
				},
			},
		},
	})
	defer func() {
		// Closing the application closes the database bundle, which
		// closes the connection factory, and so the pools of the
		// connections it opened, then the dialect and configuration
		// factories.
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The database feature is opt-in: its bundle provides the three
	// factories and the creator of the connections, the configs bundle
	// registers the gorm configuration drivers (the standard one), and
	// the dialects bundle registers the SQLite, MySQL and PostgreSQL
	// dialect drivers. A program needing SQLite only may register
	// sqlite.NewBundle() in place of dialects.NewBundle().
	for _, b := range []flam.IBundle{database.NewBundle(), configs.NewBundle(), dialects.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}
	if err := a.Boot(); err != nil {
		return err
	}

	// The connection factory is taken from the container, as any value:
	// a service would take it, or a connection, as a parameter of its
	// provider.
	return a.Invoke(func(connections flam.IDatabaseConnectionFactory) error {
		// Available lists the ids of the configured connections, opened
		// or not: the factory opens a connection on its first Get only.
		fmt.Println("1. The configured connections:", connections.Available())

		// Get opens the connection on its first call, and returns the
		// same connection afterwards: a connection is a pool of database
		// connections, shared by every consumer, and safe for concurrent
		// use.
		conn, err := connections.Get("main")
		if err != nil {
			return err
		}
		fmt.Printf("2. Connection %q opened, on the %s dialect\n", conn.Id(), conn.Name())

		// A connection has the methods of a *gorm.DB, which Gorm also
		// returns: AutoMigrate creates the table of the model, and its
		// unique index, when missing. Real programs rather create their
		// schema with the migration feature, as the migration examples
		// show.
		if err := conn.AutoMigrate(&product{}); err != nil {
			return err
		}
		fmt.Println("3. The products table is created")

		if err := crud(conn); err != nil {
			return err
		}

		// The audit connection logs its statements with the gorm logger
		// of its "verbose" configuration: the lines below the step are
		// written by gorm, not by the example.
		audit, err := connections.Get("audit")
		if err != nil {
			return err
		}
		fmt.Println("5. The audit connection logs its statements:")
		if err := audit.AutoMigrate(&product{}); err != nil {
			return err
		}
		if err := audit.Create(&product{Code: "A-1", Price: 1}).Error; err != nil {
			return err
		}

		// The factory errors wrap the sentinel errors of the factory
		// package, and the creator errors those of the database package,
		// so that errors.Is tells why a connection is unavailable.
		fmt.Println("6. Errors:")
		if _, err := connections.Get("unknown"); errors.Is(err, factory.ErrUnknownID) {
			fmt.Println("   an id with no configuration fails with factory.ErrUnknownID:", err)
		}
		if _, err := connections.Get("broken"); errors.Is(err, database.ErrOpen) {
			fmt.Println("   a connection failing to open fails with database.ErrOpen:", err)
		}
		return nil
	})
}

// crud creates, reads, updates and deletes products with the connection,
// with the plain gorm methods every connection has.
func crud(
	conn flam.IDatabaseConnection,
) error {
	fmt.Println("4. Reading and writing rows with gorm:")

	// Create sets the primary key and the timestamps of the products.
	products := []product{{Code: "D42", Price: 100}, {Code: "F11", Price: 250}, {Code: "Z99", Price: 75}}
	if err := conn.Create(&products).Error; err != nil {
		return err
	}
	fmt.Printf("   created %d products, the first of id %d\n", len(products), products[0].Id)

	// First reads the first row matching the conditions.
	var found product
	if err := conn.First(&found, "code = ?", "F11").Error; err != nil {
		return err
	}
	fmt.Printf("   found %s, priced %d, created at %s\n", found.Code, found.Price, found.CreatedAt.Format("15:04:05"))

	// Updates changes the given fields, and the UpdatedAt timestamp.
	if err := conn.Model(&found).Updates(map[string]any{"price": 200}).Error; err != nil {
		return err
	}
	fmt.Println("   updated its price to", found.Price)

	// Where, Order and Find read several rows.
	var cheap []product
	if err := conn.Where("price < ?", 150).Order("price").Find(&cheap).Error; err != nil {
		return err
	}
	for _, p := range cheap {
		fmt.Printf("   cheap product: %s at %d\n", p.Code, p.Price)
	}

	// The unique index refuses a second product of the same code: gorm
	// returns the error of the driver.
	if err := conn.Create(&product{Code: "D42"}).Error; err != nil {
		fmt.Println("   a duplicate code is refused:", err)
	}

	// Delete removes the row of the primary key of the product.
	if err := conn.Delete(&products[2]).Error; err != nil {
		return err
	}
	var count int64
	if err := conn.Model(&product{}).Count(&count).Error; err != nil {
		return err
	}
	fmt.Println("   deleted Z99, products left:", count)
	return nil
}
