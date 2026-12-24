// Command store shows the stores of the database feature and the record
// helpers built on them: creating, finding, paging, filtering, updating,
// soft deleting, recovering and removing records with database.Request
// queries, rather than with gorm statements written by hand.
//
// Run it from the root of the repository:
//
//	go run ./examples/database/store
//
// It needs no external service: the database is a SQLite file in a
// temporary directory, removed when the program ends.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"gorm.io/gorm"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// author is a soft deleted model: embedding gorm.Model gives it the Id,
// timestamps and the DeletedAt field, so that deleting an author only
// sets DeletedAt, and the queries leave it out until it is recovered.
type author struct {
	gorm.Model
	Name string

	// Books is a has-many relation, preloaded by the requests naming it
	// with AddRelation. The record helpers never write the relations of
	// a record: each record is written on its own.
	Books []book
}

// book is the related model of author.
type book struct {
	gorm.Model
	AuthorID uint
	Title    string
	Year     int

	// Subtitle is nullable: a sql.NullString stores NULL when not valid.
	// database.NullString, and its siblings for the other types, build
	// the valid ones.
	Subtitle sql.NullString
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the example, so that its deferred cleanups run before main
// exits, even on failure.
func run() error {
	dir, err := os.MkdirTemp("", "flam-example-store-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	// A SQLite dialect over a file and a connection over it, the
	// connection taking the default gorm configuration, the "standard"
	// one of the standard configuration driver. As YAML:
	//
	//	flam:
	//	  database:
	//	    dialects:
	//	      main: {driver: flam.database.dialects.driver.sqlite, path: <dir>/library.db}
	//	    connections:
	//	      main: {dialect: main}
	a := app.New(container.Bag{
		"flam": container.Bag{
			"database": container.Bag{
				"dialects": container.Bag{
					"main": container.Bag{
						factory.ConfigFieldDriver: sqlite.Driver,
						sqlite.ConfigFieldPath:    filepath.Join(dir, "library.db"),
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

	// Only the bundles needed: the database feature, the standard gorm
	// configuration driver and the SQLite dialect driver.
	for _, b := range []flam.IBundle{database.NewBundle(), standard.NewBundle(), sqlite.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	// The store is a value of the application like any other: a provider
	// creates it from the connection and the clock of the container, so
	// that the services needing it take it as a parameter. The clock is
	// provided by the core clock bundle; the store times the statements
	// with it, so that a test decorating the clock controls the
	// timestamps of the records.
	if err := a.Provide(func(connections flam.IDatabaseConnectionFactory, clock flam.IClock) (flam.IDatabaseStore, error) {
		conn, err := connections.Get("main")
		if err != nil {
			return nil, err
		}
		// The last argument is the publisher of the events of the
		// records embedding flam.Record, as the events example shows:
		// nil publishes none.
		return database.NewStore(conn, clock, nil)
	}); err != nil {
		return err
	}

	return a.Invoke(func(store flam.IDatabaseStore) error {
		ctx := context.Background()

		// Connection returns the connection of the store, a full gorm
		// connection.
		if err := store.Connection().AutoMigrate(&author{}, &book{}); err != nil {
			return err
		}
		fmt.Println("1. The authors and books tables are created")

		if err := seed(ctx, store); err != nil {
			return err
		}
		if err := find(ctx, store); err != nil {
			return err
		}
		if err := update(ctx, store); err != nil {
			return err
		}
		return remove(ctx, store)
	})
}

// seed creates the authors and their books with database.Create, which
// writes each record in a transaction of its own, setting its primary
// key and timestamps.
func seed(
	ctx context.Context,
	store flam.IDatabaseStore,
) error {
	fmt.Println("2. Creating records with database.Create:")
	for _, entry := range []struct {
		name  string
		books []book
	}{
		{"Ursula K. Le Guin", []book{
			{Title: "The Left Hand of Darkness", Year: 1969},
			{Title: "The Dispossessed", Year: 1974, Subtitle: database.NullString("An Ambiguous Utopia")},
		}},
		{"Isaac Asimov", []book{{Title: "Foundation", Year: 1951}, {Title: "I, Robot", Year: 1950}}},
		{"Mary Shelley", []book{{Title: "Frankenstein", Year: 1818}}},
	} {
		a := &author{Name: entry.name}
		if err := database.Create(ctx, store, a); err != nil {
			return err
		}
		for _, b := range entry.books {
			b.AuthorID = a.ID
			if err := database.Create(ctx, store, &b); err != nil {
				return err
			}
		}
		fmt.Printf("   author %d: %s, with %d book(s)\n", a.ID, a.Name, len(entry.books))
	}
	return nil
}

// find reads records with requests: a database.Request holds the filters,
// sorts, relations to preload, offset and limit of a query, built with
// its chained methods.
func find(
	ctx context.Context,
	store flam.IDatabaseStore,
) error {
	fmt.Println("3. Finding records with requests:")

	// Find answers a page of the records the request selects, along with
	// the number of records its filters select, for the pagers of an
	// API. The field and operator of a filter are written into the query
	// as given, so they must never come from user input: only the value
	// is bound as a parameter.
	request := (&database.Request{}).
		AddFilter("year", ">=", 1950).
		AddSort("year", flam.RequestSortDesc).
		Page(0, 2)
	books, total, err := database.Find[book](ctx, store, request)
	if err != nil {
		return err
	}
	fmt.Printf("   the first page of the books since 1950, newest first: %d of %d\n", len(books), total)
	for _, b := range books {
		fmt.Printf("     %d %s\n", b.Year, b.Title)
	}

	// The next page: the request is left as it is by Find, so it can be
	// changed and run again.
	request.Page(2, 2)
	books, _, err = database.Find[book](ctx, store, request)
	if err != nil {
		return err
	}
	fmt.Printf("   the second page: %d book(s), %s\n", len(books), books[0].Title)

	// A text filter, case insensitive with the "like" operator, and
	// database.SearchTerm escaping the term typed by a user, so that its
	// "%" and "_" match themselves rather than anything.
	request = (&database.Request{}).AddTextFilter("title", database.SearchTerm("the"))
	books, _, err = database.Find[book](ctx, store, request)
	if err != nil {
		return err
	}
	fmt.Printf("   %d titles hold \"the\", whatever its case\n", len(books))

	// Get answers the first record the request selects, or nil. The
	// relation preloads the books of the author, the condition keeping
	// those after 1970 only.
	request = (&database.Request{}).
		AddFilter("name", "=", "Ursula K. Le Guin").
		AddRelation("Books", "year > 1970")
	found, err := database.Get[author](ctx, store, request)
	if err != nil {
		return err
	}
	fmt.Printf("   %s, with %d book after 1970: %s (%s)\n",
		found.Name, len(found.Books), found.Books[0].Title, found.Books[0].Subtitle.String)

	missing, err := database.Get[author](ctx, store, (&database.Request{}).AddFilter("name", "=", "Nobody"))
	if err != nil {
		return err
	}
	fmt.Println("   Get answers nil when nothing matches:", missing == nil)

	// Exists tells whether the filters select a record, and ExistsOther
	// whether they select a record other than the one of an id: the
	// check of a unique value, when creating and when updating a record.
	byName := (&database.Request{}).AddFilter("name", "=", "Isaac Asimov")
	exists, err := database.Exists[author](ctx, store, byName)
	if err != nil {
		return err
	}
	other, err := database.ExistsOther[author](ctx, store, byName, uint(2))
	if err != nil {
		return err
	}
	fmt.Printf("   an author named Isaac Asimov exists: %v, other than author 2: %v\n", exists, other)
	return nil
}

// update changes records with database.Update, writing the fields named,
// and the update timestamp.
func update(
	ctx context.Context,
	store flam.IDatabaseStore,
) error {
	fmt.Println("4. Updating records with database.Update:")
	b, err := database.Get[book](ctx, store, (&database.Request{}).AddFilter("title", "=", "Foundation"))
	if err != nil {
		return err
	}

	// Only the fields named are written, by their names in the model,
	// even when zero, so that a field can be cleared: the Year changed
	// below is not written.
	b.Subtitle = database.NullString("The Foundation Trilogy, book 1")
	b.Year = 0
	if err := database.Update(ctx, store, b, []string{"Subtitle"}); err != nil {
		return err
	}
	stored, err := database.Get[book](ctx, store, (&database.Request{}).AddFilter("id", "=", b.ID))
	if err != nil {
		return err
	}
	fmt.Printf("   %s now has the subtitle %q, its year still %d\n", stored.Title, stored.Subtitle.String, stored.Year)

	// Updating a record not stored fails with database.ErrNoRecord, which
	// also is a gorm.ErrRecordNotFound.
	ghost := &book{Model: gorm.Model{ID: 999}, Title: "Ghost"}
	if err := database.Update(ctx, store, ghost, []string{"Title"}); errors.Is(err, database.ErrNoRecord) {
		fmt.Println("   updating a record not stored fails:", err)
	}
	return nil
}

// remove soft deletes, recovers and removes records.
func remove(
	ctx context.Context,
	store flam.IDatabaseStore,
) error {
	fmt.Println("5. Removing records:")
	shelley, err := database.Get[author](ctx, store, (&database.Request{}).AddFilter("name", "=", "Mary Shelley"))
	if err != nil {
		return err
	}

	// Remove soft deletes a model of a DeletedAt field: the queries leave
	// it out, unless the request asks for the soft deleted records too.
	if err := database.Remove(ctx, store, shelley, false); err != nil {
		return err
	}
	_, visible, err := database.Find[author](ctx, store, &database.Request{})
	if err != nil {
		return err
	}
	_, all, err := database.Find[author](ctx, store, &database.Request{SoftDeleted: true})
	if err != nil {
		return err
	}
	fmt.Printf("   Mary Shelley is soft deleted: %d authors visible, %d with the soft deleted\n", visible, all)

	// Recover clears its DeletedAt field.
	if err := database.Recover(ctx, store, shelley); err != nil {
		return err
	}
	_, visible, err = database.Find[author](ctx, store, &database.Request{})
	if err != nil {
		return err
	}
	fmt.Printf("   recovered: %d authors visible\n", visible)

	// A permanent Remove deletes the row for good.
	if err := database.Remove(ctx, store, shelley, true); err != nil {
		return err
	}
	_, all, err = database.Find[author](ctx, store, &database.Request{SoftDeleted: true})
	if err != nil {
		return err
	}
	fmt.Printf("   removed for good: %d authors, soft deleted ones included\n", all)

	// RemoveWhere deletes for good every record the filters select, and
	// refuses a request of no filter rather than emptying the table.
	removed, err := database.RemoveWhere[book](ctx, store, (&database.Request{}).AddFilter("year", "<", 1960))
	if err != nil {
		return err
	}
	fmt.Printf("   removed the %d books older than 1960\n", removed)
	if _, err := database.RemoveWhere[book](ctx, store, &database.Request{}); errors.Is(err, gorm.ErrMissingWhereClause) {
		fmt.Println("   a request of no filter is refused:", err)
	}
	return nil
}
