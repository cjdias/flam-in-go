// Command basics shows the migration feature: defining migrations in Go,
// providing them to the container, configuring the migrators applying
// them to a database, and listing, applying and reverting them one by one
// or all at once, along with the errors of a failing or irreversible
// migration.
//
// Run it from the root of the repository:
//
//	go run ./examples/migration/basics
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

// exec returns a migration step running the SQL statement with the
// connection. The connection given to Up and Down is the one of the
// transaction the migration runs in, along with its record: a failing
// migration leaves neither its changes nor its record, on the databases
// whose schema changes are transactional, as SQLite and PostgreSQL.
func exec(
	sql string,
) func(flam.IDatabaseConnection) error {
	return func(conn flam.IDatabaseConnection) error {
		return conn.Exec(sql).Error
	}
}

// appMigrations returns the migrations of the "app" group. A migration
// is identified by its id within its group: the id is recorded in the
// database once applied, so it must never change afterwards. The
// migrations that do not depend on one another are applied in id order,
// so ids sorting as they are to be applied, such as numbered ones, are
// the usual choice.
func appMigrations() []flam.IMigration {
	return []flam.IMigration{
		// NewMigration takes the id, the description, the group, the ids
		// of the migrations to apply before it, none here, and the
		// functions applying and reverting it.
		migration.NewMigration("001", "create the users table", "app", nil,
			exec("create table users (id integer primary key, name text not null)"),
			exec("drop table users")),
		migration.NewMigration("002", "add the email of the users", "app", nil,
			exec("alter table users add column email text"),
			exec("alter table users drop column email")),
		// The steps can be any Go code, such as gorm statements.
		migration.NewMigration("003", "add the admin user", "app", nil,
			func(conn flam.IDatabaseConnection) error {
				return conn.Exec("insert into users (name, email) values (?, ?)", "admin", "admin@example.com").Error
			},
			exec("delete from users where name = 'admin'")),
	}
}

// reportMigrations returns the migrations of the "reports" group, applied
// by another migrator to the same database: the migrators record the
// migrations by group and id, so that several of them share a database.
func reportMigrations() []flam.IMigration {
	return []flam.IMigration{
		migration.NewMigration("001", "create the reports table", "reports", nil,
			exec("create table reports (id integer primary key, title text)"),
			exec("drop table reports")),
		// A nil down makes the migration irreversible: reverting it fails
		// with migration.ErrIrreversible. A nil up applies nothing, and
		// only records the migration.
		migration.NewMigration("002", "import the legacy reports", "reports", nil,
			exec("insert into reports (title) values ('legacy')"),
			nil),
		// A migration failing: its transaction is rolled back, and the
		// migrations after it are not applied.
		migration.NewMigration("003", "a migration of broken SQL", "reports", nil,
			exec("create tabel oops (id integer)"),
			nil),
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
	dir, err := os.MkdirTemp("", "flam-example-migration-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	// A SQLite database, and two migrators applying their groups to it.
	// The group of a migrator is its id unless given. As YAML:
	//
	//	flam:
	//	  database:
	//	    dialects:
	//	      main: {driver: flam.database.dialects.driver.sqlite, path: <dir>/app.db}
	//	    connections:
	//	      main: {dialect: main}
	//	  migration:
	//	    migrators:
	//	      app: {connection: main}
	//	      reporting: {connection: main, group: reports}
	a := app.New(container.Bag{
		"flam": container.Bag{
			"database": container.Bag{
				"dialects": container.Bag{
					"main": container.Bag{
						factory.ConfigFieldDriver: sqlite.Driver,
						sqlite.ConfigFieldPath:    filepath.Join(dir, "app.db"),
					},
				},
				"connections": container.Bag{
					"main": container.Bag{database.ConfigFieldDialect: "main"},
				},
			},
			"migration": container.Bag{
				"migrators": container.Bag{
					// The migrator "app", of the group "app", its id.
					"app": container.Bag{
						migration.ConfigFieldConnection: "main",
					},
					// The migrator "reporting", of the group "reports".
					"reporting": container.Bag{
						migration.ConfigFieldConnection: "main",
						migration.ConfigFieldGroup:      "reports",
					},
				},
			},
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The migration feature needs the database feature, whose
	// connections it applies the migrations with.
	for _, b := range []flam.IBundle{
		database.NewBundle(), standard.NewBundle(), sqlite.NewBundle(), migration.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	// The migrations are provided in the migration.MigrationGroup
	// container group, one provider per migration: each migrator takes
	// those of its group. A feature of the application provides its own
	// migrations along with its other values, so that the migrations
	// live with the code they serve.
	for _, m := range append(appMigrations(), reportMigrations()...) {
		if err := a.Provide(func() flam.IMigration { return m }, dig.Group(migration.MigrationGroup)); err != nil {
			return err
		}
	}

	return a.Invoke(func(migrators flam.IMigratorFactory, connections flam.IDatabaseConnectionFactory) error {
		// The migrator of the id is created on its first Get, with the
		// migrations of its group, ordered once, and the table recording
		// the migrations applied, created when missing.
		m, err := migrators.Get("app")
		if err != nil {
			return err
		}
		fmt.Println("1. The migrations of the app group, none applied yet:")
		if err := list(m); err != nil {
			return err
		}
		fmt.Printf("   CanUp=%v CanDown=%v\n", m.CanUp(), m.CanDown())

		// Up applies the first pending migration, UpAll every pending one,
		// stopping at the first failure.
		fmt.Println("2. Applying the migrations:")
		info, err := m.Up()
		if err != nil {
			return err
		}
		fmt.Printf("   Up applied %s: %s\n", info.Id, info.Description)
		applied, err := m.UpAll()
		if err != nil {
			return err
		}
		for _, info := range applied {
			fmt.Printf("   UpAll applied %s: %s\n", info.Id, info.Description)
		}
		if err := list(m); err != nil {
			return err
		}
		if _, err := m.Up(); errors.Is(err, migration.ErrNoPending) {
			fmt.Println("   Up with nothing pending fails:", err)
		}

		// Down reverts the last applied migration, DownAll every applied
		// one, the last applied first.
		fmt.Println("3. Reverting the migrations:")
		info, err = m.Down()
		if err != nil {
			return err
		}
		fmt.Printf("   Down reverted %s: %s\n", info.Id, info.Description)
		reverted, err := m.DownAll()
		if err != nil {
			return err
		}
		for _, info := range reverted {
			fmt.Printf("   DownAll reverted %s: %s\n", info.Id, info.Description)
		}
		if _, err := m.Down(); errors.Is(err, migration.ErrNoInstalled) {
			fmt.Println("   Down with nothing applied fails:", err)
		}

		// The reporting migrator applies its group to the same database.
		fmt.Println("4. A failing migration stops UpAll, rolled back:")
		reporting, err := migrators.Get("reporting")
		if err != nil {
			return err
		}
		applied, err = reporting.UpAll()
		for _, info := range applied {
			fmt.Printf("   UpAll applied %s: %s\n", info.Id, info.Description)
		}
		if errors.Is(err, migration.ErrUp) {
			fmt.Println("   then failed:", err)
		}
		if err := list(reporting); err != nil {
			return err
		}

		fmt.Println("5. An irreversible migration cannot be reverted:")
		if _, err := reporting.Down(); errors.Is(err, migration.ErrIrreversible) {
			fmt.Println("   Down failed:", err)
		}

		// The records of the migrations applied, by group and id, in the
		// table migration.RecordTable of the database.
		conn, err := connections.Get("main")
		if err != nil {
			return err
		}
		var records []struct {
			MigrationGroup string
			MigrationId    string
		}
		if err := conn.Table(migration.RecordTable).Order("migration_group, sequence").Scan(&records).Error; err != nil {
			return err
		}
		fmt.Printf("6. The records of the %s table:\n", migration.RecordTable)
		for _, r := range records {
			fmt.Printf("   group %s, migration %s\n", r.MigrationGroup, r.MigrationId)
		}
		return nil
	})
}

// list prints the migrations of the migrator, in the order they are
// applied, with the time each applied one was applied at.
func list(
	m flam.IMigrator,
) error {
	infos, err := m.List()
	if err != nil {
		return err
	}
	for _, info := range infos {
		state := "pending"
		if info.InstalledAt != nil {
			state = "applied at " + info.InstalledAt.Format("15:04:05")
		}
		fmt.Printf("   %s %-28s %s\n", info.Id, info.Description, state)
	}
	return nil
}
