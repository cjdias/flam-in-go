// Command postgres shows the PostgreSQL dialect driver of the database
// feature: configuring a dialect from the parts of a server address,
// opening a connection retried while the server starts, and running a
// store, its record helpers, a retried transaction and a snapshot on it.
//
// Run it from the root of the repository, giving the URL of a PostgreSQL
// database the example may create a table in, then drop it:
//
//	FLAM_EXAMPLE_POSTGRES_URL=postgres://postgres:secret@127.0.0.1:5432/flam?sslmode=disable \
//		go run ./examples/database/postgres
//
// such as the one of a server started with:
//
//	docker run --rm -p 5432:5432 -e POSTGRES_PASSWORD=secret -e POSTGRES_DB=flam postgres
//
// Without FLAM_EXAMPLE_POSTGRES_URL it prints how to run it and exits.
package main

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"os"
	"time"

	"gorm.io/gorm"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/postgres"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// envURL is the environment variable holding the URL of the database.
const envURL = "FLAM_EXAMPLE_POSTGRES_URL"

// note is the model of the example, in a table of its own name, so that
// the example never touches the tables of the database it is given.
type note struct {
	gorm.Model
	Text  string
	Views int
}

// TableName returns the table of the notes, dropped at the end.
func (note) TableName() string {
	return "flam_example_notes"
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the example, so that its deferred cleanups run before main
// exits, even on failure.
func run() error {
	raw := os.Getenv(envURL)
	if raw == "" {
		fmt.Printf("%s is not set: this example needs a PostgreSQL database. Run it with:\n\n", envURL)
		fmt.Printf("  %s=postgres://postgres:secret@127.0.0.1:5432/flam?sslmode=disable go run ./examples/database/postgres\n", envURL)
		return nil
	}
	dialect, err := dialectOf(raw)
	if err != nil {
		return err
	}

	// As YAML, with the values of the URL:
	//
	//	flam:
	//	  database:
	//	    dialects:
	//	      main:
	//	        driver: flam.database.dialects.driver.postgres
	//	        host: 127.0.0.1
	//	        port: 5432
	//	        database: flam
	//	        username: postgres
	//	        password: secret
	//	        params: {sslmode: disable}
	//	    connections:
	//	      main: {dialect: main, connect_retries: 5, connect_retry_delay: 500ms}
	a := app.New(container.Bag{
		"flam": container.Bag{
			"database": container.Bag{
				"dialects": container.Bag{"main": dialect},
				"connections": container.Bag{
					"main": container.Bag{
						database.ConfigFieldDialect: "main",
						// A server started along with the application, as
						// by a docker compose file, may not accept
						// connections yet: the opening is retried, after
						// 500ms, 1s, 2s and so on.
						database.ConfigFieldConnectRetries:    5,
						database.ConfigFieldConnectRetryDelay: "500ms",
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

	for _, b := range []flam.IBundle{database.NewBundle(), standard.NewBundle(), postgres.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	return a.Invoke(func(connections flam.IDatabaseConnectionFactory, clock flam.IClock) error {
		conn, err := connections.Get("main")
		if err != nil {
			return err
		}
		var version string
		if err := conn.Raw("select version()").Scan(&version).Error; err != nil {
			return err
		}
		fmt.Printf("1. Connected to the %s dialect: %.40s...\n", conn.Name(), version)

		if err := conn.AutoMigrate(&note{}); err != nil {
			return err
		}
		// The table is dropped at the end, whatever happens.
		defer func() {
			if err := conn.Migrator().DropTable(&note{}); err != nil {
				log.Println("drop:", err)
			}
		}()
		fmt.Println("2. The table", note{}.TableName(), "is created")

		store, err := database.NewStore(conn, clock, nil)
		if err != nil {
			return err
		}
		ctx := context.Background()

		n := &note{Text: "hello postgres"}
		if err := database.Create(ctx, store, n); err != nil {
			return err
		}
		fmt.Printf("3. Note %d created with database.Create\n", n.ID)

		// A read-modify-write transaction retried on the serialization
		// failures and deadlocks PostgreSQL reports under contention, as
		// database.IsTransient tells. On PostgreSQL a failed statement
		// aborts its transaction: the whole transaction is retried, never
		// a statement on its own.
		err = database.Retry(ctx, func(ctx context.Context) error {
			return store.Transaction(ctx, func(ctx context.Context) error {
				var current note
				if err := store.DB(ctx).First(&current, n.ID).Error; err != nil {
					return err
				}
				current.Views++
				return database.Update(ctx, store, &current, []string{"Views"})
			})
		}, database.RetryOptions{Clock: clock, Attempts: 5, Delay: 20 * time.Millisecond})
		if err != nil {
			return err
		}
		fmt.Println("4. Its views are incremented in a retried transaction")

		// A snapshot is a read only transaction of repeatable read on
		// PostgreSQL: its reads all see the data of its first statement.
		return store.Snapshot(ctx, func(ctx context.Context) error {
			notes, total, err := database.Find[note](ctx, store, &database.Request{})
			if err != nil {
				return err
			}
			fmt.Printf("5. A snapshot reads %d note(s): %q viewed %d time(s)\n", total, notes[0].Text, notes[0].Views)
			return nil
		})
	})
}

// dialectOf returns the configuration of the PostgreSQL dialect of the
// URL, such as postgres://user:password@host:port/database?sslmode=disable.
// The dialect has a field per part of the address rather than a single
// connection string, so that each one can be given apart, such as the
// password from a secret.
func dialectOf(
	raw string,
) (container.Bag, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", envURL, err)
	}
	dialect := container.Bag{
		factory.ConfigFieldDriver: postgres.Driver,
		postgres.ConfigFieldHost:  u.Hostname(),
	}
	// The missing fields take their defaults: port 5432, database
	// "flam", username "postgres" and no password.
	if port := u.Port(); port != "" {
		dialect[postgres.ConfigFieldPort] = port
	}
	if database := u.Path; len(database) > 1 {
		dialect[postgres.ConfigFieldDatabase] = database[1:]
	}
	if u.User != nil {
		dialect[postgres.ConfigFieldUsername] = u.User.Username()
		if password, ok := u.User.Password(); ok {
			dialect[postgres.ConfigFieldPassword] = password
		}
	}
	// The parameters of the keyword/value connection string, such as
	// sslmode, connect_timeout or application_name.
	params := container.Bag{}
	for key, values := range u.Query() {
		params[key] = values[0]
	}
	if len(params) > 0 {
		dialect[postgres.ConfigFieldParams] = params
	}
	return dialect, nil
}
