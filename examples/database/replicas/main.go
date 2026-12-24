// Command replicas shows a database connection with read replicas and
// extra write sources: its queries run on the replicas, its writes on the
// primary and the sources, chosen among by a policy, with the gorm
// dbresolver plugin configured by flam from the connection configuration.
//
// Run it from the root of the repository:
//
//	go run ./examples/database/replicas
//
// It needs no external service. The primary, the replicas and the source
// are SQLite files of a temporary directory, removed when the program
// ends. Real replicas are copies of the primary kept in sync by the
// database server; here each file holds different rows, so that the
// output tells which database answered each statement.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"gorm.io/gorm"
	"gorm.io/plugin/dbresolver"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// row is the model of the example: each database holds a row naming it,
// so that reading the rows tells which database was read.
type row struct {
	ID   uint
	Name string
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the example, so that its deferred cleanups run before main
// exits, even on failure.
func run() error {
	dir, err := os.MkdirTemp("", "flam-example-replicas-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	// dialect returns the configuration of a SQLite dialect over the file
	// of the name.
	dialect := func(name string) container.Bag {
		return container.Bag{
			factory.ConfigFieldDriver: sqlite.Driver,
			sqlite.ConfigFieldPath:    filepath.Join(dir, name+".db"),
		}
	}

	// Four dialects, and a connection per dialect to seed and inspect its
	// database, along with the connection "main" over them all. As YAML:
	//
	//	flam:
	//	  database:
	//	    dialects:
	//	      primary:   {driver: flam.database.dialects.driver.sqlite, path: <dir>/primary.db}
	//	      replica-1: {driver: flam.database.dialects.driver.sqlite, path: <dir>/replica-1.db}
	//	      replica-2: {driver: flam.database.dialects.driver.sqlite, path: <dir>/replica-2.db}
	//	      source:    {driver: flam.database.dialects.driver.sqlite, path: <dir>/source.db}
	//	    connections:
	//	      main:
	//	        dialect: primary
	//	        replicas: [replica-1, replica-2]
	//	        sources: [source]
	//	        policy: round_robin
	//	      primary:   {dialect: primary}
	//	      replica-1: {dialect: replica-1}
	//	      replica-2: {dialect: replica-2}
	//	      source:    {dialect: source}
	names := []string{"primary", "replica-1", "replica-2", "source"}
	dialects := container.Bag{}
	connections := container.Bag{
		"main": container.Bag{
			// The dialect of the connection: the primary database,
			// written to, and read by the transactions.
			database.ConfigFieldDialect: "primary",
			// The dialects of the read replicas: the queries run on one
			// of them, but those of a transaction.
			database.ConfigFieldReplicas: []any{"replica-1", "replica-2"},
			// The dialects of the extra write sources: the writes run on
			// one of the primary and the sources.
			database.ConfigFieldSources: []any{"source"},
			// The policy choosing among the replicas, and among the
			// sources: database.PolicyRandom, the default, or
			// database.PolicyRoundRobin, each in turn.
			database.ConfigFieldPolicy: database.PolicyRoundRobin,
		},
	}
	for _, name := range names {
		dialects[name] = dialect(name)
		connections[name] = container.Bag{database.ConfigFieldDialect: name}
	}
	a := app.New(container.Bag{
		"flam": container.Bag{
			"database": container.Bag{
				"dialects":    dialects,
				"connections": connections,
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

	return a.Invoke(func(factory flam.IDatabaseConnectionFactory) error {
		// Each database gets the table, and a row naming it.
		fmt.Println("1. Each database holds a row naming it")
		for _, name := range names {
			conn, err := factory.Get(name)
			if err != nil {
				return err
			}
			if err := conn.AutoMigrate(&row{}); err != nil {
				return err
			}
			if err := conn.Create(&row{Name: name}).Error; err != nil {
				return err
			}
		}

		// Opening "main" opens the primary, and the replicas and sources
		// through the dbresolver plugin.
		main, err := factory.Get("main")
		if err != nil {
			return err
		}

		// read returns the names of the rows the statement reads.
		read := func(tx *gorm.DB) ([]string, error) {
			var rows []row
			if err := tx.Order("id").Find(&rows).Error; err != nil {
				return nil, err
			}
			out := []string{}
			for _, r := range rows {
				out = append(out, r.Name)
			}
			return out, nil
		}

		// The queries run on the replicas, in turn with the round robin
		// policy, sparing the primary.
		fmt.Println("2. The queries run on the replicas, in turn:")
		for i := range 4 {
			got, err := read(main.Gorm())
			if err != nil {
				return err
			}
			fmt.Printf("   query %d read %v\n", i+1, got)
		}

		// The writes run on the primary and the source, in turn.
		fmt.Println("3. The writes run on the primary and the sources, in turn:")
		for _, name := range []string{"write-1", "write-2"} {
			if err := main.Create(&row{Name: name}).Error; err != nil {
				return err
			}
		}
		for _, name := range []string{"primary", "source"} {
			conn, err := factory.Get(name)
			if err != nil {
				return err
			}
			got, err := read(conn.Gorm())
			if err != nil {
				return err
			}
			fmt.Printf("   %s now holds %v\n", name, got)
		}

		// A replica lags behind the writes in real deployments: a query
		// reading what was just written asks for the primary or one of
		// the sources with the dbresolver.Write clause. Those reads are
		// spread among the primary and the sources by the policy too,
		// in turn with round robin, as the writes are.
		fmt.Println("4. dbresolver.Write reads from the primary and the sources, in turn, to read one's own writes:")
		for i := range 2 {
			got, err := read(main.Clauses(dbresolver.Write))
			if err != nil {
				return err
			}
			fmt.Printf("   query %d read %v\n", i+1, got)
		}

		// A transaction runs every statement, its queries included, on
		// the dialect of the connection, the primary, so that it reads
		// what it writes.
		fmt.Println("5. A transaction reads and writes on the primary:")
		return main.Transaction(func(tx *gorm.DB) error {
			got, err := read(tx)
			if err != nil {
				return err
			}
			fmt.Printf("   the transaction read %v\n", got)
			return nil
		})
	})
}
