// Command boot shows the migrations applied when the application boots,
// as a service does on its start, and the logger adaptors reporting their
// progress: the standard one, writing to the logger of the application,
// and one written by the program, plugged in as a driver of its own.
//
// Run it from the root of the repository:
//
//	go run ./examples/migration/boot
//
// It needs no external service: the database is a SQLite file in a
// temporary directory, removed when the program ends.
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	flamlog "github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/streams/console"
	"github.com/cjdias/flam-in-go/pkg/flam/migration"
	"github.com/cjdias/flam-in-go/pkg/flam/migration/loggers"
	logstandard "github.com/cjdias/flam-in-go/pkg/flam/migration/loggers/standard"
)

// printerDriver is the driver name of the logger adaptors of the program,
// held by the driver field of their configuration.
const printerDriver = "example.migration.loggers.driver.printer"

// printer is a migration logger adaptor printing the progress of the
// migrations to the standard output, prefixed. Any type implementing
// flam.IMigrationLoggerAdaptor can report the progress of a migrator,
// such as one sending it to a chat channel of the operators.
type printer struct {
	id     string
	prefix string
}

// compile time check that printer implements IMigrationLoggerAdaptor
var _ flam.IMigrationLoggerAdaptor = printer{}

// Id returns the id of the adaptor in its factory.
func (p printer) Id() string { return p.id }

// UpStart, UpError, UpDone, DownStart, DownError and DownDone report the
// steps of a migration applied or reverted.
func (p printer) UpStart(info flam.MigrationInfo) { p.print("applying", info, nil) }
func (p printer) UpError(info flam.MigrationInfo, err error) {
	p.print("failed to apply", info, err)
}
func (p printer) UpDone(info flam.MigrationInfo)    { p.print("applied", info, nil) }
func (p printer) DownStart(info flam.MigrationInfo) { p.print("reverting", info, nil) }
func (p printer) DownError(info flam.MigrationInfo, err error) {
	p.print("failed to revert", info, err)
}
func (p printer) DownDone(info flam.MigrationInfo) { p.print("reverted", info, nil) }

// print prints a step of a migration.
func (p printer) print(
	step string,
	info flam.MigrationInfo,
	err error,
) {
	line := fmt.Sprintf("   %s %s %s: %s", p.prefix, step, info.Id, info.Description)
	if err != nil {
		line += " (" + err.Error() + ")"
	}
	fmt.Println(line)
}

// printerCreator creates the printers, for the logger adaptor factory,
// which uses the first creator of its group accepting a configuration.
type printerCreator struct{}

// compile time check that printerCreator implements the creator interface
var _ flam.IMigrationLoggerAdaptorCreator = printerCreator{}

// Accept accepts the configurations of the printer driver.
func (printerCreator) Accept(bag flam.IBag) bool {
	return bag.String(factory.ConfigFieldDriver) == printerDriver
}

// Create returns the printer of the configuration: the factory sets its
// id in the factory.ConfigFieldId field.
func (printerCreator) Create(bag flam.IBag) (flam.IMigrationLoggerAdaptor, error) {
	return printer{id: bag.String(factory.ConfigFieldId), prefix: bag.String("prefix", ">")}, nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the example, so that its deferred cleanups run before main
// exits, even on failure.
func run() error {
	dir, err := os.MkdirTemp("", "flam-example-migration-boot-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	// As YAML:
	//
	//	flam:
	//	  log:
	//	    flusher: {period: 0}
	//	    streams:
	//	      console: {driver: flam.log.streams.driver.console, channels: [flam.migration], level: info}
	//	  database:
	//	    dialects:
	//	      main: {driver: flam.database.dialects.driver.sqlite, path: <dir>/app.db, params: {_busy_timeout: "5000"}}
	//	    connections:
	//	      main: {dialect: main}
	//	  migration:
	//	    boot: true
	//	    defaults:
	//	      loggers:
	//	        standard: {level_start: debug}
	//	    loggers:
	//	      printer: {driver: example.migration.loggers.driver.printer, prefix: "[audit]"}
	//	    migrators:
	//	      app: {connection: main}
	//	      audit: {connection: main, logger: printer}
	values := container.Bag{
		"flam": container.Bag{
			"database": container.Bag{
				"dialects": container.Bag{
					"main": container.Bag{
						factory.ConfigFieldDriver: sqlite.Driver,
						sqlite.ConfigFieldPath:    filepath.Join(dir, "app.db"),
						// The instances of an application booting at once
						// wait for one another on the SQLite write lock:
						// the busy timeout makes them wait, rather than
						// fail, as the migration package advises.
						sqlite.ConfigFieldParams: container.Bag{"_busy_timeout": "5000"},
					},
				},
				"connections": container.Bag{
					"main": container.Bag{database.ConfigFieldDialect: "main"},
				},
			},
			"migration": container.Bag{
				// Boot applies every pending migration of every migrator
				// configured, in migrator id order, when the application
				// boots: a broken migration fails the boot, so that the
				// service never runs on a database it does not know.
				"boot": true,
				"loggers": container.Bag{
					"printer": container.Bag{
						factory.ConfigFieldDriver: printerDriver,
						"prefix":                  "[audit]",
					},
				},
				"migrators": container.Bag{
					// The migrator "app" takes the default logger
					// adaptor, the standard one, set as the default by
					// the bundle of the standard driver.
					"app": container.Bag{migration.ConfigFieldConnection: "main"},
					// The migrator "audit" names its logger adaptor; an
					// empty one would leave it without logger.
					"audit": container.Bag{
						migration.ConfigFieldConnection: "main",
						migration.ConfigFieldLogger:     "printer",
					},
				},
			},
		},
	}
	// The log configuration is set by path, with the constants of the log
	// packages, as any value of a bag can be.
	for path, value := range map[string]any{
		// The logger keeps its entries until flushed, every second by
		// default: the example flushes it itself, so that the entries
		// show at once.
		flamlog.FlusherPeriodConfigPath: 0,
		// A console stream of the channel of the migration entries, the
		// default channel of the standard adaptor, at the info level.
		flamlog.StreamConfigPath + ".console": container.Bag{
			factory.ConfigFieldDriver:   console.Driver,
			console.ConfigFieldChannels: []any{"flam.migration"},
			console.ConfigFieldLevel:    "info",
		},
		// The standard adaptor logs the start of each migration at the
		// debug level rather than info, so that the console stream, of
		// the info level, keeps only the ends and the failures. Its
		// channel and its other levels keep their defaults.
		logstandard.DefaultLevelStartConfigPath: "debug",
	} {
		if err := values.Set(path, value); err != nil {
			return err
		}
	}
	a := app.New(values)
	defer func() {
		// Closing the application flushes the logger a last time.
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// loggers.NewBundle registers the logger adaptor drivers, the
	// standard one; the printer creator is provided in the creator group
	// of the logger adaptor factory, as a driver bundle would.
	for _, b := range []flam.IBundle{
		database.NewBundle(), standard.NewBundle(), sqlite.NewBundle(), migration.NewBundle(), loggers.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}
	if err := a.Provide(func() flam.IMigrationLoggerAdaptorCreator { return printerCreator{} },
		dig.Group(migration.LoggerCreatorGroup)); err != nil {
		return err
	}

	exec := func(sql string) func(flam.IDatabaseConnection) error {
		return func(conn flam.IDatabaseConnection) error { return conn.Exec(sql).Error }
	}
	for _, m := range []flam.IMigration{
		migration.NewMigration("001", "create the users table", "app", nil,
			exec("create table users (id integer primary key)"), exec("drop table users")),
		migration.NewMigration("002", "create the roles table", "app", nil,
			exec("create table roles (id integer primary key)"), exec("drop table roles")),
		migration.NewMigration("001", "create the audit table", "audit", nil,
			exec("create table audit (id integer primary key)"), exec("drop table audit")),
	} {
		if err := a.Provide(func() flam.IMigration { return m }, dig.Group(migration.MigrationGroup)); err != nil {
			return err
		}
	}

	// Booting applies the migrations: those of "app" first, reported by
	// the standard adaptor as log entries, then those of "audit",
	// printed by the printer at once.
	fmt.Println("1. Booting the application applies the pending migrations:")
	if err := a.Boot(); err != nil {
		return err
	}
	fmt.Println("2. The standard adaptor logged its entries, written when the logger is flushed:")
	if err := a.Invoke(func(logger flam.ILogger) error { return logger.Flush() }); err != nil {
		return err
	}

	// The failures are reported too: reverting a migration of the audit
	// migrator failing.
	fmt.Println("3. The adaptors report the failures as well:")
	return a.Invoke(func(migrators flam.IMigratorFactory, connections flam.IDatabaseConnectionFactory) error {
		conn, err := connections.Get("main")
		if err != nil {
			return err
		}
		// The table is dropped behind the back of the migrator, so that
		// reverting its migration fails.
		if err := conn.Exec("drop table audit").Error; err != nil {
			return err
		}
		audit, err := migrators.Get("audit")
		if err != nil {
			return err
		}
		if _, err := audit.Down(); errors.Is(err, migration.ErrDown) {
			fmt.Println("   Down failed:", err)
		}
		// The failure entry of the standard adaptor, had the app migrator
		// failed, would hold the error in its logstandard.ContextFieldError
		// field, along with the migration id and description.
		return nil
	})
}
