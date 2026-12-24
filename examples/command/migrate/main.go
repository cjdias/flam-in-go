// Command migrate shows the ready-made migrate command of flam: an
// application holding migrations runs "app migrate status", "app migrate
// up" and "app migrate down" to list, apply and revert them on a SQLite
// database, without writing any command of its own.
//
// Run it from the root of the repository:
//
//	go run ./examples/command/migrate
//
// It needs no external service: the SQLite database lives in a temporary
// directory, removed at the end. Each step runs a new application, with
// the command line set in the configuration at command.ArgsConfigPath, as
// a deployment would run the program once per command.
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing/fstest"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/command"
	"github.com/cjdias/flam-in-go/pkg/flam/command/commands"
	"github.com/cjdias/flam-in-go/pkg/flam/command/commands/migration"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	dbstandard "github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	flammigration "github.com/cjdias/flam-in-go/pkg/flam/migration"
)

// sqlFiles holds the SQL of the file migration. A real program embeds a
// directory with //go:embed into an embed.FS; any fs.FS works, such as
// this in-memory one, so that the example stays a single file. The ".up.sql"
// file applies the migration and the ".down.sql" one reverts it.
var sqlFiles = fstest.MapFS{
	"sql/002_posts.up.sql": {Data: []byte(
		// {{serial}} is a template function rendering the auto-incremented
		// integer type of the dialect, so that one file fits every database.
		"CREATE TABLE posts (id {{serial}} PRIMARY KEY, user_id INTEGER NOT NULL, title TEXT NOT NULL);",
	)},
	"sql/002_posts.down.sql": {Data: []byte("DROP TABLE posts;")},
}

// migrations returns the migrations of the application. A migration has an
// id, a description, the group of the migrators applying it, and the ids
// of the migrations it depends on, applied before it.
func migrations() []flam.IMigration {
	return []flam.IMigration{
		// A migration written in Go, with a function applying it and one
		// reverting it, both given the database connection.
		flammigration.NewMigration("001", "create the users table", "main", nil,
			func(c flam.IDatabaseConnection) error {
				return c.Exec("CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL)").Error
			},
			func(c flam.IDatabaseConnection) error {
				return c.Exec("DROP TABLE users").Error
			}),
		// A migration of SQL files, depending on the first one.
		flammigration.NewFileMigration("002", "create the posts table", "main", []string{"001"},
			sqlFiles, "sql/002_posts"),
	}
}

// run runs a new application with the command line args, against the
// SQLite database at dbPath, and closes it.
func run(dbPath string, args ...string) error {
	// The equivalent YAML of this configuration is:
	//
	//	flam:
	//	  command:
	//	    args: [migrate, up]          # the command line; os.Args when unset
	//	  database:
	//	    dialects:
	//	      main:
	//	        driver: flam.database.dialects.driver.sqlite
	//	        path: /tmp/.../app.db
	//	    connections:
	//	      main: {dialect: main}
	//	  migration:
	//	    migrators:
	//	      main: {connection: main}   # applies the migrations of group "main"
	a := app.New(container.Bag{
		command.ArgsConfigPath: args,
		// The dialect tells how to open the database: the SQLite driver,
		// with the path of its file.
		database.DialectConfigPath + ".main": container.Bag{
			factory.ConfigFieldDriver: sqlite.Driver,
			sqlite.ConfigFieldPath:    dbPath,
		},
		// The connection "main" opens the database of the dialect "main".
		database.ConnectionConfigPath + ".main": container.Bag{
			database.ConfigFieldDialect: "main",
		},
		// The migrator "main" applies the migrations of its group, its id
		// unless flammigration.ConfigFieldGroup is set, on the connection
		// "main". It records the applied migrations in the
		// flammigration.RecordTable table of that database.
		flammigration.MigratorConfigPath + ".main": container.Bag{
			flammigration.ConfigFieldConnection: "main",
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The database feature with its gorm configuration driver and the
	// SQLite dialect, the migration feature, the command feature, and the
	// ready-made commands, among which migrate (commands.NewBundle
	// registers migration.NewBundle, the bundle of the migrate command).
	for _, b := range []flam.IBundle{
		database.NewBundle(),
		dbstandard.NewBundle(),
		sqlite.NewBundle(),
		flammigration.NewBundle(),
		command.NewBundle(),
		commands.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	// The migrations are provided in the migration group, each by its own
	// provider.
	for _, m := range migrations() {
		if err := a.Provide(func() flam.IMigration { return m }, dig.Group(flammigration.MigrationGroup)); err != nil {
			return err
		}
	}

	return a.Run()
}

func main() {
	// example holds the steps, so that its deferred removal of the
	// temporary directory runs before log.Fatal ends the program.
	if err := example(); err != nil {
		log.Fatal(err)
	}
}

// example runs the steps of the example in a temporary directory.
func example() error {
	dir, err := os.MkdirTemp("", "flam-migrate-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	dbPath := filepath.Join(dir, "app.db")

	// The steps, each a run of the program with its command line. The
	// migrate command writes what it does to the standard output.
	steps := []struct {
		title string
		args  []string
	}{
		{"the migrate command, as listed by help", []string{command.HelpCommand, migration.Name}},
		{"nothing is applied yet", []string{migration.Name, migration.ActionStatus}},
		{"apply every pending migration (up is the default action)", []string{migration.Name}},
		{"running it again does nothing", []string{migration.Name, migration.ActionUp}},
		{"both are applied now", []string{migration.Name, migration.ActionStatus}},
		{"revert the last applied migration, of the migrator main only", []string{migration.Name, migration.ActionDown, "main"}},
		{"the first one stays applied", []string{migration.Name, migration.ActionStatus}},
	}
	for i, step := range steps {
		fmt.Printf("%d. %s\n   $ app %s\n", i+1, step.title, strings.Join(step.args, " "))
		if err := run(dbPath, step.args...); err != nil {
			return err
		}
		fmt.Println()
	}

	// An unknown action fails the run with the error of the command,
	// wrapping migration.ErrInvalidAction.
	fmt.Println("8. an unknown action fails\n   $ app migrate sideways")
	if err := run(dbPath, migration.Name, "sideways"); errors.Is(err, migration.ErrInvalidAction) {
		fmt.Println("   the run fails:", err)
	}
	return nil
}
