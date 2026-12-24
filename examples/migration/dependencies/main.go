// Command dependencies shows the groups and the dependencies of the
// migrations: the migrations of several features of an application,
// provided apart, each naming the migrations it must come after, ordered
// by their migrator; and the errors of an unknown dependency, of a
// dependency cycle and of a duplicate id, telling a broken set of
// migrations before anything is applied.
//
// Run it from the root of the repository:
//
//	go run ./examples/migration/dependencies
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
	"github.com/cjdias/flam-in-go/pkg/flam/migration"
)

// applying returns a migration step printing that the migration is
// applied, and running the SQL.
func applying(
	id string,
	sql string,
) func(flam.IDatabaseConnection) error {
	return func(conn flam.IDatabaseConnection) error {
		fmt.Println("   applying", id)
		return conn.Exec(sql).Error
	}
}

// m returns the migration of the id, group and dependencies, running the
// SQL, and reverted by nothing.
func m(
	id string,
	group string,
	dependencies []string,
	sql string,
) flam.IMigration {
	return migration.NewMigration(id, "migration "+id, group, dependencies,
		applying(id, sql), func(flam.IDatabaseConnection) error { return nil })
}

// usersMigrations are the migrations of the users feature. Their ids are
// prefixed by the feature, so that the features never pick the same one.
func usersMigrations() []flam.IMigration {
	return []flam.IMigration{
		m("users-1", "shop", nil, "create table users (id integer primary key)"),
	}
}

// ordersMigrations are the migrations of the orders feature, which need
// the users table: "orders-1" depends on "users-1", so that it is applied
// after it, although "orders-1" sorts first.
func ordersMigrations() []flam.IMigration {
	return []flam.IMigration{
		m("orders-2", "shop", []string{"orders-1"}, "create index orders_user on orders (user_id)"),
		m("orders-1", "shop", []string{"users-1"},
			"create table orders (id integer primary key, user_id integer references users (id))"),
	}
}

// brokenMigrations are migrations of groups of no migrator of the
// application but the broken ones of step 3: a migrator takes the
// migrations of its group only.
func brokenMigrations() []flam.IMigration {
	return []flam.IMigration{
		// "unknown" depends on a migration of no one.
		m("a", "unknown", []string{"missing"}, "select 1"),
		// "cycle" holds two migrations depending on one another.
		m("a", "cycle", []string{"b"}, "select 1"),
		m("b", "cycle", []string{"a"}, "select 1"),
		// "duplicate" holds two migrations of the same id.
		m("a", "duplicate", nil, "select 1"),
		m("a", "duplicate", nil, "select 2"),
	}
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the example, so that its deferred cleanups run before main
// exits, even on failure.
func run() error {
	dir, err := os.MkdirTemp("", "flam-example-migration-deps-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	// A migrator per group, all on the same database. The defaults of the
	// fields of the migrators, at migration.MigratorDefaultsConfigPath,
	// spare repeating the connection on each. As YAML:
	//
	//	flam:
	//	  database:
	//	    dialects:
	//	      main: {driver: flam.database.dialects.driver.sqlite, path: <dir>/shop.db}
	//	    connections:
	//	      main: {dialect: main}
	//	  migration:
	//	    defaults:
	//	      migrators: {connection: main}
	//	    migrators:
	//	      shop: {}
	//	      unknown: {}
	//	      cycle: {}
	//	      duplicate: {}
	migrators := container.Bag{}
	for _, id := range []string{"shop", "unknown", "cycle", "duplicate"} {
		migrators[id] = container.Bag{}
	}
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
			"migration": container.Bag{
				"migrators": migrators,
			},
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	for _, b := range []flam.IBundle{
		database.NewBundle(), standard.NewBundle(), sqlite.NewBundle(), migration.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	// The default connection of the migrators, set on the configuration
	// rather than given to app.New, to show the path of the default.
	if err := a.Invoke(func(cfg flam.IConfig) error {
		return cfg.Set(migration.DefaultConnectionConfigPath, "main")
	}); err != nil {
		return err
	}

	// Each feature provides its migrations, in any order: the migrator
	// orders them.
	all := append(append(append([]flam.IMigration{}, ordersMigrations()...), usersMigrations()...), brokenMigrations()...)
	for _, mig := range all {
		if err := a.Provide(func() flam.IMigration { return mig }, dig.Group(migration.MigrationGroup)); err != nil {
			return err
		}
	}

	return a.Invoke(func(factory flam.IMigratorFactory) error {
		shop, err := factory.Get("shop")
		if err != nil {
			return err
		}

		// Every migration comes after the ones it depends on, the others
		// in id order: users-1, then orders-1, then orders-2.
		infos, err := shop.List()
		if err != nil {
			return err
		}
		fmt.Println("1. The order of the shop migrations, from their dependencies:")
		for _, info := range infos {
			fmt.Println("  ", info.Id)
		}

		fmt.Println("2. UpAll applies them in that order:")
		if _, err := shop.UpAll(); err != nil {
			return err
		}

		// A broken set of migrations fails the creation of its migrator,
		// before anything is applied.
		fmt.Println("3. A broken set of migrations fails its migrator:")
		for _, tc := range []struct {
			id       string
			sentinel error
		}{
			{"unknown", migration.ErrUnknownDependency},
			{"cycle", migration.ErrDependencyCycle},
			{"duplicate", migration.ErrDuplicateMigration},
		} {
			if _, err := factory.Get(tc.id); errors.Is(err, tc.sentinel) {
				fmt.Printf("   %s: %v\n", tc.id, err)
			}
		}
		return nil
	})
}
