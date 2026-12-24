// Command database shows the database rate limit store: the token buckets
// held in a table of a relational database, for the applications sharing
// a database but no Redis server. Two stores stand for two instances of
// an application; the example then looks into the table, shows the
// cleanup of the buckets full again, and a store whose table is created by
// the application rather than by the store.
//
// Run it from the root of the repository:
//
//	go run ./examples/ratelimit/database
//
// It needs no external service: the databases are SQLite files in a
// temporary directory, removed at the end. The stores work the same on
// MySQL and PostgreSQL, only the dialect of the connection changing.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores"
	rldatabase "github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/database"
)

// manualClock is the clock of the container, but for Now, which returns a
// time moved forward by Advance only, so that the example moves the time
// of the stores by hand rather than waiting.
type manualClock struct {
	flam.IClock

	mu  sync.Mutex
	now time.Time
}

// Now returns the time of the clock.
func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Advance moves the time of the clock forward by d.
func (c *manualClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the whole example, so that its deferred cleanups run before
// main reports an error.
func run() error {
	dir, err := os.MkdirTemp("", "flam-ratelimit-database-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	// The equivalent YAML, with the paths of the temporary directory:
	//
	//	flam:
	//	  database:
	//	    dialects:
	//	      main:  {driver: flam.database.dialects.driver.sqlite, path: /tmp/.../main.db, params: {_busy_timeout: 5000, _journal_mode: WAL}}
	//	      audit: {driver: flam.database.dialects.driver.sqlite, path: /tmp/.../audit.db}
	//	    connections:
	//	      main:  {dialect: main}
	//	      audit: {dialect: audit}
	//	  ratelimit:
	//	    stores:
	//	      instance-a: {driver: flam.ratelimit.stores.driver.database, connection: main, cleanup: 10s}
	//	      instance-b: {driver: flam.ratelimit.stores.driver.database, connection: main, cleanup: 10s}
	//	      audit:      {driver: flam.ratelimit.stores.driver.database, connection: audit, migrate: false}
	bag := container.Bag{}
	for path, value := range map[string]any{
		database.DialectConfigPath + ".main": container.Bag{
			factory.ConfigFieldDriver: sqlite.Driver,
			sqlite.ConfigFieldPath:    filepath.Join(dir, "main.db"),
			// SQLite serializes the writes: a busy timeout makes a write
			// wait for another rather than fail with "database is
			// locked", and WAL lets the reads run during a write.
			sqlite.ConfigFieldParams: container.Bag{"_busy_timeout": 5000, "_journal_mode": "WAL"},
		},
		database.ConnectionConfigPath + ".main": container.Bag{database.ConfigFieldDialect: "main"},
		database.DialectConfigPath + ".audit": container.Bag{
			factory.ConfigFieldDriver: sqlite.Driver,
			sqlite.ConfigFieldPath:    filepath.Join(dir, "audit.db"),
		},
		database.ConnectionConfigPath + ".audit": container.Bag{database.ConfigFieldDialect: "audit"},
		// The audit store leaves its table to the application.
		ratelimit.StoreConfigPath + ".audit": container.Bag{
			factory.ConfigFieldDriver:        rldatabase.Driver,
			rldatabase.ConfigFieldConnection: "audit",
			// the store creates or updates its table with gorm
			// AutoMigrate when created, unless false: then the
			// application creates it, with rldatabase.Migrate, or with
			// the migration of rldatabase.NewMigration when it migrates
			// its database with the migration feature
			rldatabase.ConfigFieldMigrate: false,
		},
	} {
		if err := bag.Set(path, value); err != nil {
			return err
		}
	}
	for _, id := range []string{"instance-a", "instance-b"} {
		if err := bag.Set(ratelimit.StoreConfigPath+"."+id, container.Bag{
			factory.ConfigFieldDriver: rldatabase.Driver,
			// the id of the connection in the database connection factory
			rldatabase.ConfigFieldConnection: "main",
			// how often a take deletes the rows of the buckets full again
			// (1m unless set), no goroutine running in the background
			rldatabase.ConfigFieldCleanup: "10s",
		}); err != nil {
			return err
		}
	}

	a := app.New(bag)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	// The database bundles first, so that they close after the stores:
	// database.NewBundle provides the connection factory, standard the
	// default gorm configuration, sqlite the SQLite dialect driver.
	for _, b := range []flam.IBundle{
		database.NewBundle(), standard.NewBundle(), sqlite.NewBundle(),
		ratelimit.NewBundle(), stores.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}
	// The stores read the time from the clock of the container, replaced
	// here by decorating it with the manual clock.
	clock := &manualClock{now: time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)}
	if err := a.Decorate(func(c flam.IClock) flam.IClock {
		clock.IClock = c
		return clock
	}); err != nil {
		return err
	}

	return a.Invoke(func(sf flam.IRateLimitStoreFactory, cf flam.IDatabaseConnectionFactory) error {
		ctx := context.Background()
		limit := flam.RateLimit{Rate: 1, Burst: 2} // 2 in a burst, then 1/s

		// 1. The stores of the two instances share the rows of the main
		// database: the burst of a key is spent across them.
		storeA, err := sf.Get("instance-a") // creates the table, as migrate is true
		if err != nil {
			return err
		}
		storeB, err := sf.Get("instance-b")
		if err != nil {
			return err
		}
		fmt.Println("1. client-1 and client-2 send requests to both instances, under 2 in a burst then 1/s")
		for _, step := range []struct {
			name  string
			store flam.IRateLimitStore
			key   string
		}{
			{"instance-a", storeA, "client-1"}, {"instance-b", storeB, "client-1"},
			{"instance-a", storeA, "client-1"}, {"instance-b", storeB, "client-2"},
		} {
			allowed, wait, err := step.store.Take(ctx, step.key, limit)
			if err != nil {
				return err
			}
			fmt.Printf("   %s take %s: allowed=%v wait=%s\n", step.name, step.key, allowed, wait)
		}

		// 2. A bucket is a row of the rldatabase.Table table: its key and
		// the time it is full again, in microseconds since the epoch. A
		// take is a single conditional update of the row, so that the
		// database takes the tokens atomically, without locking.
		conn, err := cf.Get("main")
		if err != nil {
			return err
		}
		if err := printRows(conn, clock, "2. the rows of the "+rldatabase.Table+" table:"); err != nil {
			return err
		}

		// 3. Once the cleanup interval elapsed, a take deletes the rows
		// of the buckets full again, which change nothing as a missing
		// bucket is a full one.
		clock.Advance(11 * time.Second)
		if _, _, err := storeA.Take(ctx, "client-3", limit); err != nil {
			return err
		}
		if err := printRows(conn, clock, "3. 11s later, a take of client-3 cleaned the full buckets up:"); err != nil {
			return err
		}

		// 4. The audit store does not create its table: its takes fail
		// with ratelimit.ErrStorage until the application creates it.
		audit, err := sf.Get("audit")
		if err != nil {
			return err
		}
		_, _, err = audit.Take(ctx, "client-1", limit)
		fmt.Println("4. audit store, before its table exists: errors.Is(err, ratelimit.ErrStorage) =",
			errors.Is(err, ratelimit.ErrStorage))
		auditConn, err := cf.Get("audit")
		if err != nil {
			return err
		}
		if err := rldatabase.Migrate(auditConn.Gorm()); err != nil {
			return err
		}
		allowed, _, err := audit.Take(ctx, "client-1", limit)
		if err != nil {
			return err
		}
		fmt.Println("   after rldatabase.Migrate created it: take allowed =", allowed)
		return nil
	})
}

// printRows prints the title and the rows of the buckets of the
// connection, with the time each one is full again.
func printRows(conn flam.IDatabaseConnection, clock *manualClock, title string) error {
	var rows []rldatabase.Row
	if err := conn.Order("id").Find(&rows).Error; err != nil {
		return err
	}
	fmt.Println(title)
	for _, row := range rows {
		fmt.Printf("   id=%s full_at=%d (full again in %s)\n",
			row.ID, row.FullAt, time.UnixMicro(row.FullAt).Sub(clock.Now()))
	}
	return nil
}
