// Command retry shows how the database feature deals with transient
// failures: database.Retry running a unit of work again when it fails
// with a transient error, such as a locked database, a deadlock or a
// serialization failure; the classification of the errors; the end of the
// retries; and the retries of the opening of a connection, configured
// with its connect_retries and connect_retry_delay fields.
//
// Run it from the root of the repository:
//
//	go run ./examples/database/retry
//
// It needs no external service: the database is a SQLite file in a
// temporary directory, removed when the program ends. Its contention is
// real: a transaction holds the write lock of the database while another
// writer fails, then succeeds once retried.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// event is the model written by the competing writers.
type event struct {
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
	dir, err := os.MkdirTemp("", "flam-example-retry-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	// As YAML:
	//
	//	flam:
	//	  database:
	//	    dialects:
	//	      main:
	//	        driver: flam.database.dialects.driver.sqlite
	//	        path: <dir>/events.db
	//	        params: {_busy_timeout: "0"}
	//	      unreachable:
	//	        driver: flam.database.dialects.driver.sqlite
	//	        path: <dir>/missing/unreachable.db
	//	    connections:
	//	      main: {dialect: main}
	//	      unreachable: {dialect: unreachable, connect_retries: 2, connect_retry_delay: 20ms}
	a := app.New(container.Bag{
		"flam": container.Bag{
			"database": container.Bag{
				"dialects": container.Bag{
					"main": container.Bag{
						factory.ConfigFieldDriver: sqlite.Driver,
						sqlite.ConfigFieldPath:    filepath.Join(dir, "events.db"),
						// No busy timeout: a writer meeting the lock of
						// another fails at once with "database is
						// locked", rather than waiting, so that the
						// example shows a transient failure. Real
						// programs keep a busy timeout and also retry.
						sqlite.ConfigFieldParams: container.Bag{"_busy_timeout": "0"},
					},
					// A database that cannot be opened, its directory
					// missing, as a server not up yet would be.
					"unreachable": container.Bag{
						factory.ConfigFieldDriver: sqlite.Driver,
						sqlite.ConfigFieldPath:    filepath.Join(dir, "missing", "unreachable.db"),
					},
				},
				"connections": container.Bag{
					"main": container.Bag{database.ConfigFieldDialect: "main"},
					"unreachable": container.Bag{
						database.ConfigFieldDialect: "unreachable",
						// The opening, which pings the database, is
						// retried twice when it fails, after 20ms then
						// 40ms, the delay doubling up to
						// database.ConnectRetryMaxDelay. The default is no
						// retry, as an application failing to start is
						// usually restarted by its supervisor.
						database.ConfigFieldConnectRetries:    2,
						database.ConfigFieldConnectRetryDelay: "20ms",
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

	for _, b := range []flam.IBundle{database.NewBundle(), standard.NewBundle(), sqlite.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	return a.Invoke(func(connections flam.IDatabaseConnectionFactory, clock flam.IClock) error {
		conn, err := connections.Get("main")
		if err != nil {
			return err
		}
		if err := conn.AutoMigrate(&event{}); err != nil {
			return err
		}
		ctx := context.Background()

		if err := contention(ctx, conn, clock); err != nil {
			return err
		}
		if err := classification(ctx, clock); err != nil {
			return err
		}

		// The opening of the unreachable connection is tried three times,
		// the first and two retries, waiting with the clock of the
		// container, then fails with database.ErrOpen.
		fmt.Println("4. The opening of a connection retried, as configured:")
		start := time.Now()
		if _, err := connections.Get("unreachable"); errors.Is(err, database.ErrOpen) {
			fmt.Printf("   failed after its retries, about %s: %v\n",
				time.Since(start).Round(10*time.Millisecond), err)
		}
		return nil
	})
}

// contention runs a writer meeting the write lock of a transaction, and
// succeeding once retried, after the transaction committed.
func contention(
	ctx context.Context,
	conn flam.IDatabaseConnection,
	clock flam.IClock,
) error {
	fmt.Println("1. A writer meets the lock of a transaction, and is retried:")
	locked := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)

	// The holder writes in a transaction, taking the write lock of the
	// SQLite database, and keeps it until released.
	go func() {
		done <- conn.Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(&event{Name: "holder"}).Error; err != nil {
				return err
			}
			close(locked)
			<-release
			return nil
		})
	}()
	<-locked

	// The unit of work given to Retry is the whole work, run again from
	// its start: here a single insert, run in the transaction gorm opens
	// for it. No statement is ever retried on its own by a connection,
	// as only the caller knows whether running it again is safe.
	attempts := 0
	err := database.Retry(ctx, func(ctx context.Context) error {
		attempts++
		err := conn.WithContext(ctx).Create(&event{Name: "writer"}).Error
		fmt.Printf("   attempt %d: %v\n", attempts, errorOrOK(err))
		if attempts == 1 {
			// The holder commits once the writer failed, releasing the
			// lock for the retry.
			close(release)
			if err := <-done; err != nil {
				return err
			}
		}
		return err
	}, database.RetryOptions{
		// The clock waited with between the attempts, required: the one
		// of the container, which a test may replace with a fake one.
		Clock: clock,
		// The attempts, the first one included, 3 by default.
		Attempts: 5,
		// The wait before the first retry, doubled before each next one,
		// up to MaxDelay: 50ms and 1s by default.
		Delay:    10 * time.Millisecond,
		MaxDelay: 100 * time.Millisecond,
	})
	if err != nil {
		return err
	}
	var count int64
	if err := conn.Model(&event{}).Count(&count).Error; err != nil {
		return err
	}
	fmt.Printf("   both writes are stored: %d events\n", count)
	return nil
}

// classification shows which errors are retried, and how Retry ends.
func classification(
	ctx context.Context,
	clock flam.IClock,
) error {
	// IsTransient tells the errors worth retrying: the PostgreSQL
	// serialization failures and deadlocks, the MySQL deadlocks and lock
	// wait timeouts, the SQLite locked databases, and the connections
	// lost before anything was sent on them. A connection lost once a
	// statement was sent is not transient: the server may have committed
	// the work.
	fmt.Println("2. The errors database.IsTransient tells transient:")
	for _, err := range []error{
		errors.New("database is locked"),
		gorm.ErrRecordNotFound,
		errors.New("UNIQUE constraint failed: users.email"),
	} {
		fmt.Printf("   %-40q transient: %v\n", err.Error(), database.IsTransient(err))
	}

	fmt.Println("3. How Retry ends:")
	options := database.RetryOptions{Clock: clock, Attempts: 3, Delay: time.Millisecond}

	// An error that is not transient is returned at once, unchanged.
	calls := 0
	err := database.Retry(ctx, func(context.Context) error {
		calls++
		return gorm.ErrRecordNotFound
	}, options)
	fmt.Printf("   a permanent error is returned after %d call: %v\n", calls, err)

	// A transient error lasting beyond the attempts fails with
	// database.ErrRetry, joined with the error of the last attempt, and
	// the number of attempts in the context of the *flam.Error.
	err = database.Retry(ctx, func(context.Context) error {
		return errors.New("database is locked")
	}, options)
	var flamErr *flam.Error
	if errors.Is(err, database.ErrRetry) && errors.As(err, &flamErr) {
		fmt.Printf("   exhausted after %v attempts: %v\n", flamErr.Context()[database.ErrorFieldAttempts], err)
	}

	// A custom classification, here retrying a timeout of the
	// application too.
	errTimeout := errors.New("remote timeout")
	calls = 0
	err = database.Retry(ctx, func(context.Context) error {
		calls++
		if calls < 3 {
			return errTimeout
		}
		return nil
	}, database.RetryOptions{
		Clock: clock,
		Delay: time.Millisecond,
		IsTransient: func(err error) bool {
			return errors.Is(err, errTimeout) || database.IsTransient(err)
		},
	})
	fmt.Printf("   a custom classification succeeded after %d calls: %v\n", calls, errorOrOK(err))

	// A context done stops the retries, the error telling both
	// database.ErrRetry and the error of the context.
	cancelled, cancel := context.WithCancel(ctx)
	err = database.Retry(cancelled, func(context.Context) error {
		cancel()
		return errors.New("database is locked")
	}, options)
	// The error joins the one of the context and the one of the last
	// attempt, on two lines: they are printed on one here.
	fmt.Printf("   a cancelled context stops the retries: canceled=%v, %s\n",
		errors.Is(err, context.Canceled), strings.ReplaceAll(err.Error(), "\n", "; "))
	return nil
}

// errorOrOK returns the error, or "ok" when nil, to print.
func errorOrOK(
	err error,
) any {
	if err == nil {
		return "ok"
	}
	return err
}
