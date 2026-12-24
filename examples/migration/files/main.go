// Command files shows the migrations written as SQL files: each migration
// of migration.NewFileMigration runs the SQL of a file to be applied, and
// of another to be reverted, rendered first as a text/template for the
// dialect of the database, so that a single set of files serves SQLite,
// PostgreSQL and MySQL.
//
// Run it from the root of the repository:
//
//	go run ./examples/migration/files
//
// It needs no external service: the database is a SQLite file in a
// temporary directory, removed when the program ends.
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"testing/fstest"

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

// files returns the SQL files of the migrations. Real programs embed a
// directory of files in the binary, so that the migrations ship with it:
//
//	//go:embed sql
//	var files embed.FS
//
// The example builds the same file system in memory, so that its single
// main.go is all it needs.
func files() fs.FS {
	return fstest.MapFS{
		// The file applying the migration "sql/001_tags" ends with
		// migration.UpFileSuffix, the one reverting it with
		// migration.DownFileSuffix.
		//
		// serial is the type of an auto-incremented integer column:
		// "serial" on PostgreSQL, "integer auto_increment" on MySQL and
		// "integer" on SQLite, whose integer primary keys auto-increment.
		"sql/001_tags" + migration.UpFileSuffix: {Data: []byte(`
			create table tags (
				id {{ serial }} primary key,
				name varchar(50) not null
			);
		`)},
		"sql/001_tags" + migration.DownFileSuffix: {Data: []byte(`drop table tags;`)},

		// A file may hold several statements, as the SQLite and
		// PostgreSQL drivers run them in one call, as does the MySQL one
		// with the "multiStatements" parameter. resetSequence moves the
		// sequence of the id column past the explicit ids inserted, on
		// PostgreSQL, and renders nothing elsewhere; postgres tells
		// whether the dialect is PostgreSQL, for the SQL of its own.
		"sql/002_seed" + migration.UpFileSuffix: {Data: []byte(`
			insert into tags (id, name) values (1, 'go'), (2, 'sql');
			{{ resetSequence "tags" }}
			{{ if postgres }}comment on table tags is 'the tags';{{ end }}
		`)},
		"sql/002_seed" + migration.DownFileSuffix: {Data: []byte(`delete from tags where id in (1, 2);`)},

		// A file of nothing but spaces runs nothing, such as the one of a
		// migration only recorded on SQLite.
		"sql/003_index" + migration.UpFileSuffix: {Data: []byte(`
			{{ if postgres }}create index concurrently tags_name on tags (name);{{ end }}
		`)},
		// The down file of 003 is missing: reverting it fails with
		// migration.ErrFile.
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
	dir, err := os.MkdirTemp("", "flam-example-migration-files-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	// As YAML:
	//
	//	flam:
	//	  database:
	//	    dialects:
	//	      main: {driver: flam.database.dialects.driver.sqlite, path: <dir>/app.db}
	//	    connections:
	//	      main: {dialect: main}
	//	  migration:
	//	    migrators:
	//	      main: {connection: main}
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
					"main": container.Bag{migration.ConfigFieldConnection: "main"},
				},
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

	// NewFileMigration takes the id, description, group and dependencies
	// of the migration, as NewMigration does, then the file system and
	// the name of its files, without their suffix.
	fsys := files()
	for _, m := range []flam.IMigration{
		migration.NewFileMigration("001", "create the tags table", "main", nil, fsys, "sql/001_tags"),
		migration.NewFileMigration("002", "seed the tags", "main", nil, fsys, "sql/002_seed"),
		migration.NewFileMigration("003", "index the tag names", "main", nil, fsys, "sql/003_index"),
	} {
		if err := a.Provide(func() flam.IMigration { return m }, dig.Group(migration.MigrationGroup)); err != nil {
			return err
		}
	}

	return a.Invoke(func(migrators flam.IMigratorFactory, connections flam.IDatabaseConnectionFactory) error {
		m, err := migrators.Get("main")
		if err != nil {
			return err
		}
		applied, err := m.UpAll()
		if err != nil {
			return err
		}
		fmt.Println("1. The file migrations are applied:")
		for _, info := range applied {
			fmt.Printf("   %s: %s\n", info.Id, info.Description)
		}

		conn, err := connections.Get("main")
		if err != nil {
			return err
		}
		var names []string
		if err := conn.Table("tags").Order("id").Pluck("name", &names).Error; err != nil {
			return err
		}
		fmt.Println("2. The tags seeded:", names)

		// The SQL of a missing file, or failing to render or to run,
		// fails with migration.ErrFile, the path of the file in the
		// context of the error. Each *flam.Error of the chain, such as
		// the error of the migrator wrapping the one of the migration,
		// holds the context fields of its own level only:
		// flam.ErrorContext merges those of the whole chain, the outer
		// errors winning, to read the path set deep in it.
		fmt.Println("3. Reverting 003, whose down file is missing, fails:")
		if _, err = m.Down(); errors.Is(err, migration.ErrFile) {
			fmt.Printf("   %v\n   path: %v\n", err, flam.ErrorContext(err)[migration.ErrorFieldPath])
		}
		return nil
	})
}
