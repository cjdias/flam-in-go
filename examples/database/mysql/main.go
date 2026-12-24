// Command mysql shows the MySQL dialect driver of the database feature,
// for MySQL and MariaDB: configuring a dialect from the parts of a server
// address, opening a connection retried while the server starts, and
// running a store, its record helpers, a retried transaction and a
// snapshot on it.
//
// Run it from the root of the repository, giving the URL of a MySQL
// schema the example may create a table in, then drop it:
//
//	FLAM_EXAMPLE_MYSQL_URL=mysql://root:secret@127.0.0.1:3306/flam go run ./examples/database/mysql
//
// such as the one of a server started with:
//
//	docker run --rm -p 3306:3306 -e MYSQL_ROOT_PASSWORD=secret -e MYSQL_DATABASE=flam mysql
//
// Without FLAM_EXAMPLE_MYSQL_URL it prints how to run it and exits.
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
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/mysql"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// envURL is the environment variable holding the URL of the database.
const envURL = "FLAM_EXAMPLE_MYSQL_URL"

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
		fmt.Printf("%s is not set: this example needs a MySQL schema. Run it with:\n\n", envURL)
		fmt.Printf("  %s=mysql://root:secret@127.0.0.1:3306/flam go run ./examples/database/mysql\n", envURL)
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
	//	        driver: flam.database.dialects.driver.mysql
	//	        host: 127.0.0.1
	//	        port: 3306
	//	        schema: flam
	//	        username: root
	//	        password: secret
	//	        params: {clientFoundRows: "true"}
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

	for _, b := range []flam.IBundle{database.NewBundle(), standard.NewBundle(), mysql.NewBundle()} {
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

		n := &note{Text: "hello mysql"}
		if err := database.Create(ctx, store, n); err != nil {
			return err
		}
		fmt.Printf("3. Note %d created with database.Create\n", n.ID)

		// A read-modify-write transaction retried on the serialization
		// MySQL deadlocks and lock wait timeouts reported under
		// contention, as database.IsTransient tells: the whole
		// transaction is retried, never a statement on its own.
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
		// MySQL: its reads all see the data of its first statement.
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

// dialectOf returns the configuration of the MySQL dialect of the URL,
// such as mysql://user:password@host:port/schema?charset=utf8mb4. The
// dialect has a field per part of the address rather than a single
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
		factory.ConfigFieldDriver: mysql.Driver,
		// The protocol, "tcp" unless changed, or "unix" for a socket
		// whose path is then the host.
		mysql.ConfigFieldProtocol: "tcp",
		mysql.ConfigFieldHost:     u.Hostname(),
	}
	// The missing fields take their defaults: port 3306, schema "flam",
	// username "root" and no password.
	if port := u.Port(); port != "" {
		dialect[mysql.ConfigFieldPort] = port
	}
	if schema := u.Path; len(schema) > 1 {
		dialect[mysql.ConfigFieldSchema] = schema[1:]
	}
	if u.User != nil {
		dialect[mysql.ConfigFieldUsername] = u.User.Username()
		if password, ok := u.User.Password(); ok {
			dialect[mysql.ConfigFieldPassword] = password
		}
	}
	// The parameters of the connection string. The dialect parses the
	// DATE and DATETIME values into time.Time on its own, unless
	// parseTime is "false". clientFoundRows makes the driver count the
	// rows found by an update, rather than those changed, so that
	// database.Update storing a record as it was does not fail with
	// database.ErrNoRecord.
	params := container.Bag{"clientFoundRows": "true"}
	for key, values := range u.Query() {
		params[key] = values[0]
	}
	dialect[mysql.ConfigFieldParams] = params
	return dialect, nil
}
