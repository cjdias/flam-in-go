// Command database shows the background jobs feature with the database
// queue driver over SQLite: handlers provided in the jobs.HandlerGroup
// container group, jobs enqueued with a JSON payload, the worker of the
// queue run as a process of the kennel of the watchdog, and the options of
// Enqueue: a delay, a maximum number of attempts, a deduplication key, and
// a job enqueued in the transaction of the caller, followed by Notify.
//
// Run it from the root of the repository:
//
//	go run ./examples/jobs/database
//
// It needs no external service: the jobs are stored in a SQLite file of a
// temporary directory, removed at the end. The example enqueues its jobs,
// waits for the handlers to run them, then closes the kennel, which ends
// the run of the application.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"go.uber.org/dig"
	"gorm.io/gorm"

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

// KindWelcome is the kind of the welcome mail jobs: the kind names the
// handler running a job, as a route names an HTTP handler.
const KindWelcome = "mail.welcome"

// Welcome is the payload of the welcome mail jobs, stored as JSON with
// the job and decoded by the handler.
type Welcome struct {
	UserId uint   `json:"user_id"`
	Email  string `json:"email"`
}

// User is a table of the application, written in the same transaction as
// a job in the step showing jobs.WithTx.
type User struct {
	ID    uint `gorm:"primaryKey"`
	Email string
}

// ran is the channel the handler reports each job it ran on, so that the
// demo knows when a job is done. A real handler would send the mail.
type ran chan flam.IJob

// welcomeHandler is the flam.IJobHandler of the welcome mail jobs. The
// application provides one handler per kind in the jobs.HandlerGroup
// container group; every queue's worker runs the jobs of their kinds.
type welcomeHandler struct {
	out ran
}

// Kind returns the kind of the jobs the handler runs, unique among the
// handlers.
func (h welcomeHandler) Kind() string {
	return KindWelcome
}

// Handle runs a job. Returning nil completes it; returning an error, or
// panicking, fails the attempt, retried after a backoff (see the retries
// example). As a job may run more than once, such as when a worker
// crashes before recording its completion, a handler must be idempotent.
func (h welcomeHandler) Handle(_ context.Context, job flam.IJob) error {
	var w Welcome
	if err := job.Decode(&w); err != nil {
		return err
	}
	fmt.Printf("   handler: welcome mail to %s (job %s, attempt %d of %d)\n", w.Email, job.Id(), job.Attempt(), job.MaxAttempts())
	h.out <- job
	return nil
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
	//	      main:
	//	        driver: flam.database.dialects.driver.sqlite
	//	        path: /tmp/.../app.db
	//	        params: {_busy_timeout: 10000, _journal_mode: WAL}
	//	    connections:
	//	      main: {dialect: main}
	//	  jobs:
	//	    queues:
	//	      default:
	//	        driver: flam.jobs.queues.driver.database
	//	        connection: main
	//	        poll: 200ms
	//	        concurrency: 2
	//	        max_attempts: 5
	//	        retention: 1h
	cfg := container.Bag{}
	must(cfg.Set(database.DialectConfigPath+".main", container.Bag{
		factory.ConfigFieldDriver: sqlite.Driver,
		sqlite.ConfigFieldPath:    filepath.Join(dir, "app.db"),
		// SQLite serializes the writes: the busy timeout makes a writer
		// wait for the lock rather than fail, as the job queues require,
		// and WAL lets the readers run along with the writer.
		sqlite.ConfigFieldParams: container.Bag{"_busy_timeout": 10000, "_journal_mode": "WAL"},
	}))
	must(cfg.Set(database.ConnectionConfigPath+".main", container.Bag{database.ConfigFieldDialect: "main"}))
	must(cfg.Set(jobs.QueueConfigPath+".default", container.Bag{
		// Every queue names its driver: here the database driver, storing
		// the jobs in the flam_jobs table, created when the queue is
		// created, unless its migrate field is false.
		factory.ConfigFieldDriver: jobsdatabase.Driver,
		// The database connection holding the table.
		jobsdatabase.ConfigFieldConnection: "main",
		// An idle worker polls the table every poll; Enqueue also wakes
		// the worker of its own process at once, so that the poll only
		// matters for the jobs whose delay ends, and for the jobs
		// enqueued by other processes.
		jobsdatabase.ConfigFieldPoll: "200ms",
		// The worker runs up to two jobs at once.
		jobsdatabase.ConfigFieldConcurrency: 2,
		// The attempts of the jobs enqueued without WithMaxAttempts.
		jobsdatabase.ConfigFieldMaxAttempts: 5,
		// The completed jobs are kept for an hour, along with their
		// deduplication keys, then deleted.
		jobsdatabase.ConfigFieldRetention: "1h",
	}))

	a := app.New(cfg)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The bundles, registered in dependency order, as the application
	// closes them in reverse order:
	//   - database, with the standard gorm configuration driver and the
	//     sqlite dialect driver, providing the connections;
	//   - jobs, providing the queue factory and the workers, in the
	//     process group of the watchdog, and jobsdatabase, its database
	//     driver. The bundle of pkg/flam/jobs/queues registers every queue
	//     driver at once instead;
	//   - watchdog, providing the kennel running the workers.
	for _, b := range []flam.IBundle{
		database.NewBundle(), dbstandard.NewBundle(), sqlite.NewBundle(),
		jobs.NewBundle(), jobsdatabase.NewBundle(),
		watchdog.NewBundle(),
	} {
		must(a.RegisterBundle(b))
	}

	// The handler, in the handler group of the jobs feature.
	out := make(ran, 10)
	must(a.Provide(func() flam.IJobHandler { return welcomeHandler{out: out} }, dig.Group(jobs.HandlerGroup)))

	// Boot, then take what the demo needs from the container before
	// running: the application must not be used from another goroutine
	// while it runs.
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
	must(conn.AutoMigrate(&User{}))
	// The worker of each queue is a process of the kennel, of the id
	// "jobs-" followed by the queue id, unless set by the process field.
	fmt.Println("1. the kennel holds the processes", kennel.Available())

	fmt.Println("2. running the application: the kennel runs the worker")
	go func() {
		demo(queue, conn, out)
		// Closing the kennel stops the worker, which waits for the jobs
		// under way, and ends the run of the application.
		if err := kennel.Close(); err != nil {
			log.Println("kennel close:", err)
		}
	}()
	must(a.Run())
	fmt.Println("8. the run returned: the worker stopped once its jobs were recorded")
	listRows(conn)
}

// listRows prints the rows of the job table. It runs once the worker
// stopped, as a worker records the outcome of a job once its handler
// returned: right after the handler reported the job, the row may still
// be running.
func listRows(conn flam.IDatabaseConnection) {
	// The jobs are rows of the flam_jobs table, which the application may
	// query with the jobsdatabase.Row model: the completed jobs are done,
	// kept for the retention. The rolled back job was never stored.
	fmt.Println("9. the rows of the job table")
	var rows []jobsdatabase.Row
	must(conn.Order("id").Find(&rows).Error)
	for _, row := range rows {
		key := ""
		if row.DedupKey != nil {
			key = *row.DedupKey
		}
		fmt.Printf("   job %d: kind %s, state %s, attempts %d/%d, key %q, payload %s\n",
			row.ID, row.Kind, row.State, row.Attempt, row.MaxAttempts, key, row.Payload)
	}
}

// demo enqueues the jobs of the example, and waits for the handler to run
// them, while the kennel runs the worker.
func demo(queue flam.IJobQueue, conn flam.IDatabaseConnection, out ran) {
	ctx := context.Background()

	// Enqueue stores the job, with its payload encoded as JSON, and
	// returns its id. The worker runs it as soon as it has a free slot.
	fmt.Println("3. enqueuing a job")
	id, err := queue.Enqueue(ctx, KindWelcome, Welcome{UserId: 1, Email: "ada@example.com"})
	must(err)
	fmt.Println("   enqueued job", id)
	wait(out)

	// WithMaxAttempts allows the job this number of attempts, rather
	// than the max_attempts of the queue, after which a failing job is
	// dead (see the retries example).
	fmt.Println("4. enqueuing a job allowed 2 attempts")
	_, err = queue.Enqueue(ctx, KindWelcome, Welcome{UserId: 2, Email: "alan@example.com"}, jobs.WithMaxAttempts(2))
	must(err)
	wait(out)

	// WithKey gives the job a deduplication key: while a job of the key is
	// stored (pending, running, or done within its retention), enqueuing
	// another one adds nothing and returns the id of the stored job.
	fmt.Println("5. enqueuing twice with the same deduplication key")
	first, err := queue.Enqueue(ctx, KindWelcome, Welcome{UserId: 3, Email: "grace@example.com"}, jobs.WithKey("welcome-3"))
	must(err)
	second, err := queue.Enqueue(ctx, KindWelcome, Welcome{UserId: 3, Email: "grace@example.com"}, jobs.WithKey("welcome-3"))
	must(err)
	// The ids come from the database: the refused insert of the second
	// job may use up an id, so that the next job skips one.
	fmt.Printf("   first id %s, second id %s: one job\n", first, second)
	job := wait(out)
	fmt.Printf("   the job holds the key %q\n", job.Key())

	// WithDelay keeps the job from running before the delay elapses;
	// WithRunAt sets the time instead. The worker finds it at the first
	// poll after its run time.
	fmt.Println("6. enqueuing a job delayed by 500ms")
	started := time.Now()
	_, err = queue.Enqueue(ctx, KindWelcome, Welcome{UserId: 4, Email: "linus@example.com"}, jobs.WithDelay(500*time.Millisecond))
	must(err)
	wait(out)
	fmt.Printf("   it ran %s after being enqueued\n", time.Since(started).Round(100*time.Millisecond))

	// WithTx enqueues the job in the gorm transaction of the caller: the
	// job exists only if the transaction commits, together with the other
	// changes of the transaction, here the new user. As the job is not
	// visible before the commit, Enqueue notifies no worker: the caller
	// calls Notify once the transaction committed, or the worker finds
	// the job at its next poll.
	fmt.Println("7. enqueuing in a transaction that commits, then one that rolls back")
	err = conn.Transaction(func(tx *gorm.DB) error {
		user := User{Email: "barbara@example.com"}
		if err := tx.Create(&user).Error; err != nil {
			return err
		}
		_, err := queue.Enqueue(ctx, KindWelcome, Welcome{UserId: user.ID, Email: user.Email}, jobs.WithTx(tx))
		return err
	})
	must(err)
	queue.Notify(ctx)
	wait(out)
	err = conn.Transaction(func(tx *gorm.DB) error {
		user := User{Email: "nobody@example.com"}
		if err := tx.Create(&user).Error; err != nil {
			return err
		}
		if _, err := queue.Enqueue(ctx, KindWelcome, Welcome{UserId: user.ID, Email: user.Email}, jobs.WithTx(tx)); err != nil {
			return err
		}
		return errors.New("the signup failed") // rolls back the user and the job
	})
	fmt.Println("   the second transaction failed:", err)
}

// wait waits for the handler to report the next job it ran.
func wait(out ran) flam.IJob {
	select {
	case job := <-out:
		return job
	case <-time.After(timeout):
		log.Fatal("the job did not run in time")
		return nil
	}
}

// must ends the program on an unexpected error, keeping the example
// focused on the feature rather than on error handling.
func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
