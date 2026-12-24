// Command retries shows how the database job queue handles failures: a
// failed attempt is retried after a backoff doubled at each attempt, a job
// out of attempts is dead and kept, with its last error, for the
// application to inspect, and a panicking handler, or a job of a kind no
// handler handles, fails its attempt like a returned error.
//
// Run it from the root of the repository:
//
//	go run ./examples/jobs/retries
//
// It needs no external service: the jobs are stored in a SQLite file of a
// temporary directory, removed at the end. The worker is run by the kennel
// of the watchdog, closed once every job of the example settled.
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

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	dbstandard "github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs"
	jobsdatabase "github.com/cjdias/flam-in-go/pkg/flam/jobs/queues/database"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// timeout bounds every wait of the example, so that a broken run fails
// rather than hanging.
const timeout = 10 * time.Second

// handler is a flam.IJobHandler calling a function, so that the example
// can define its handlers inline.
type handler struct {
	kind string
	fn   func(ctx context.Context, job flam.IJob) error
}

// Kind returns the kind of the jobs the handler runs.
func (h handler) Kind() string { return h.kind }

// Handle runs the job with the function of the handler.
func (h handler) Handle(ctx context.Context, job flam.IJob) error { return h.fn(ctx, job) }

// clock prints the time elapsed since the start of the example, so that
// the output shows the backoff between the attempts.
type clock struct {
	start time.Time
	mu    sync.Mutex
}

// log prints the message, prefixed by the time elapsed.
func (c *clock) log(format string, args ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	fmt.Printf("   [%5s] %s\n", time.Since(c.start).Round(10*time.Millisecond), fmt.Sprintf(format, args...))
}

// handlers returns the handlers of the example:
//   - "flaky" fails its first two attempts, then succeeds;
//   - "broken" always fails;
//   - "panicky" panics, which the worker recovers and counts as a failed
//     attempt.
//
// No handler handles the kind "orphan": its jobs fail with
// jobs.ErrUnknownKind.
func handlers(c *clock) []flam.IJobHandler {
	return []flam.IJobHandler{
		handler{kind: "flaky", fn: func(_ context.Context, job flam.IJob) error {
			if job.Attempt() < 3 {
				c.log("flaky: attempt %d of %d fails", job.Attempt(), job.MaxAttempts())
				return errors.New("smtp server busy")
			}
			c.log("flaky: attempt %d of %d succeeds", job.Attempt(), job.MaxAttempts())
			return nil
		}},
		handler{kind: "broken", fn: func(_ context.Context, job flam.IJob) error {
			c.log("broken: attempt %d of %d fails", job.Attempt(), job.MaxAttempts())
			return errors.New("invalid address")
		}},
		handler{kind: "panicky", fn: func(_ context.Context, job flam.IJob) error {
			c.log("panicky: attempt %d of %d panics", job.Attempt(), job.MaxAttempts())
			panic("nil map")
		}},
	}
}

func main() {
	dir, err := os.MkdirTemp("", "flam-example-jobs-")
	must(err)
	defer func() { _ = os.RemoveAll(dir) }()

	// The configuration of the example. In YAML:
	//
	//	flam:
	//	  database:
	//	    dialects:
	//	      main: {driver: flam.database.dialects.driver.sqlite, path: /tmp/.../app.db, params: {_busy_timeout: 10000}}
	//	    connections:
	//	      main: {dialect: main}
	//	  jobs:
	//	    defaults:
	//	      queues:
	//	        database: {connection: main}
	//	    queues:
	//	      default:
	//	        driver: flam.jobs.queues.driver.database
	//	        poll: 50ms
	//	        concurrency: 4
	//	        backoff: 100ms
	//	        max_backoff: 1s
	//	        max_attempts: 3
	cfg := container.Bag{}
	must(cfg.Set(database.DialectConfigPath+".main", container.Bag{
		factory.ConfigFieldDriver: sqlite.Driver,
		sqlite.ConfigFieldPath:    filepath.Join(dir, "app.db"),
		sqlite.ConfigFieldParams:  container.Bag{"_busy_timeout": 10000, "_journal_mode": "WAL"},
	}))
	must(cfg.Set(database.ConnectionConfigPath+".main", container.Bag{database.ConfigFieldDialect: "main"}))
	// The defaults of the fields of the database queues, at
	// jobs.QueueDefaultsConfigPath: every database queue without a
	// connection field uses the connection "main".
	must(cfg.Set(jobsdatabase.DefaultConnectionConfigPath, "main"))
	must(cfg.Set(jobs.QueueConfigPath+".default", container.Bag{
		factory.ConfigFieldDriver: jobsdatabase.Driver,
		// A retried job waits for its backoff, then for the next poll of
		// the worker: a short poll keeps the timings of the example close
		// to the backoff.
		jobsdatabase.ConfigFieldPoll:        "50ms",
		jobsdatabase.ConfigFieldConcurrency: 4,
		// A failed attempt is retried after the backoff, doubled at each
		// attempt (100ms, 200ms, 400ms...) up to max_backoff. The defaults
		// are 1s and 1h.
		jobsdatabase.ConfigFieldBackoff:    "100ms",
		jobsdatabase.ConfigFieldMaxBackoff: "1s",
		// The jobs are allowed 3 attempts unless enqueued with
		// jobs.WithMaxAttempts; the default is 5.
		jobsdatabase.ConfigFieldMaxAttempts: 3,
	}))

	a := app.New(cfg)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	for _, b := range []flam.IBundle{
		database.NewBundle(), dbstandard.NewBundle(), sqlite.NewBundle(),
		jobs.NewBundle(), jobsdatabase.NewBundle(),
		watchdog.NewBundle(),
	} {
		must(a.RegisterBundle(b))
	}
	c := &clock{start: time.Now()}
	for _, h := range handlers(c) {
		must(a.Provide(func() flam.IJobHandler { return h }, dig.Group(jobs.HandlerGroup)))
	}

	must(a.Boot())
	var (
		kennel flam.IKennel
		queue  flam.IJobQueue
		conn   flam.IDatabaseConnection
	)
	must(a.Invoke(func(k flam.IKennel, queues flam.IJobQueueFactory, conns flam.IDatabaseConnectionFactory) (err error) {
		kennel = k
		if queue, err = queues.Get("default"); err != nil {
			return err
		}
		conn, err = conns.Get("main")
		return err
	}))

	go func() {
		ctx := context.Background()
		fmt.Println("1. enqueuing four jobs: flaky, broken, panicky and orphan; their attempts:")
		for _, kind := range []string{"flaky", "broken", "panicky", "orphan"} {
			var opts []flam.JobOption
			if kind == "panicky" || kind == "orphan" {
				// A single attempt: these jobs are dead at once.
				opts = append(opts, jobs.WithMaxAttempts(1))
			}
			_, err := queue.Enqueue(ctx, kind, map[string]string{"to": "someone@example.com"}, opts...)
			must(err)
		}
		// The jobs settle on their own: flaky ends done, the others dead.
		// The example waits for the rows to reach these states.
		settle(conn)
		if err := kennel.Close(); err != nil {
			log.Println("kennel close:", err)
		}
	}()
	must(a.Run())

	// The dead jobs stay in the table, with the error of their last
	// attempt, until the application deletes them, such as after fixing
	// their cause and enqueuing them again. A job done after failed
	// attempts keeps the error of the last one too.
	fmt.Println("2. the rows of the job table")
	var rows []jobsdatabase.Row
	must(conn.Order("id").Find(&rows).Error)
	for _, row := range rows {
		fmt.Printf("   job %d (%s): %s after %d of %d attempts\n", row.ID, row.Kind, row.State, row.Attempt, row.MaxAttempts)
		if row.LastError != "" {
			fmt.Printf("      last error: %s\n", firstLine(row.LastError))
		}
	}

	fmt.Println("3. deleting the dead jobs")
	result := conn.Where("state = ?", jobsdatabase.StateDead).Delete(&jobsdatabase.Row{})
	must(result.Error)
	fmt.Println("   deleted", result.RowsAffected, "dead jobs")
}

// settle waits until no job of the table is pending or running, checking
// the table every 50ms. Polling is the way to wait for the dead jobs: no
// handler runs when a job dies, so nothing could signal it.
func settle(conn flam.IDatabaseConnection) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var n int64
		must(conn.Model(&jobsdatabase.Row{}).
			Where("state IN ?", []string{jobsdatabase.StatePending, jobsdatabase.StateRunning}).
			Count(&n).Error)
		if n == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	log.Fatal("the jobs did not settle in time")
}

// firstLine returns the first line of the text, as an error may span
// several lines.
func firstLine(text string) string {
	for i, r := range text {
		if r == '\n' {
			return text[:i] + " [...]"
		}
	}
	return text
}

// must ends the program on an unexpected error, keeping the example
// focused on the feature rather than on error handling.
func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
