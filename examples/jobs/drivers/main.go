// Command drivers shows an application choosing the driver of each job
// queue: a database queue for the jobs that need its guarantees, and a
// broker queue for the high volume ones, served by the same handlers and
// both run by the kennel of the watchdog. It also shows the production
// wiring of the database queue: its table created by a migration at boot
// rather than by the queue, and a broker waking its workers up at once
// when a job is enqueued, by any process.
//
// Run it from the root of the repository:
//
//	go run ./examples/jobs/drivers
//
// It needs no external service: the database is a SQLite file of a
// temporary directory, removed at the end, and the brokers use miniredis,
// started in the process by the "mini" redis connection driver.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/broker"
	brokerredis "github.com/cjdias/flam-in-go/pkg/flam/broker/brokers/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	dbstandard "github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs/queues"
	jobsbroker "github.com/cjdias/flam-in-go/pkg/flam/jobs/queues/broker"
	jobsdatabase "github.com/cjdias/flam-in-go/pkg/flam/jobs/queues/database"
	"github.com/cjdias/flam-in-go/pkg/flam/migration"
	"github.com/cjdias/flam-in-go/pkg/flam/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections/mini"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// timeout bounds every wait of the example, so that a broken run fails
// rather than hanging.
const timeout = 10 * time.Second

// KindResize is the kind of the jobs of the example, enqueued on both
// queues: the handlers are not tied to a queue, every worker running the
// jobs of the kinds it finds a handler for.
const KindResize = "image.resize"

// ran is the channel the handler reports the jobs it ran on.
type ran chan flam.IJob

// resizeHandler is the flam.IJobHandler of the resize jobs.
type resizeHandler struct {
	out ran
}

// Kind returns the kind of the jobs the handler runs.
func (h resizeHandler) Kind() string { return KindResize }

// Handle runs a job, reporting it. The job tells the queue it came from.
func (h resizeHandler) Handle(_ context.Context, job flam.IJob) error {
	var image string
	if err := job.Decode(&image); err != nil {
		return err
	}
	fmt.Printf("   resized %s, a job of the queue %q\n", image, job.Queue())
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
	//	      main: {driver: flam.database.dialects.driver.sqlite, path: /tmp/.../app.db, params: {_busy_timeout: 10000}}
	//	    connections:
	//	      main: {dialect: main}
	//	  migration:
	//	    boot: true
	//	    migrators:
	//	      main: {connection: main}
	//	  redis:
	//	    connections:
	//	      default: {driver: flam.redis.connections.driver.mini}
	//	  broker:
	//	    brokers:
	//	      wakeup: {driver: flam.broker.brokers.driver.redis, mode: pubsub}
	//	      jobs:   {driver: flam.broker.brokers.driver.redis, mode: streams, start: all, block: 100ms}
	//	  jobs:
	//	    defaults:
	//	      queues:
	//	        database: {connection: main}
	//	        broker: {broker: jobs}
	//	    queues:
	//	      reliable: {driver: flam.jobs.queues.driver.database, migrate: false, poll: 30s, broker: wakeup}
	//	      fast:     {driver: flam.jobs.queues.driver.broker, concurrency: 4}
	cfg := container.Bag{}
	must(cfg.Set(database.DialectConfigPath+".main", container.Bag{
		factory.ConfigFieldDriver: sqlite.Driver,
		sqlite.ConfigFieldPath:    filepath.Join(dir, "app.db"),
		sqlite.ConfigFieldParams:  container.Bag{"_busy_timeout": 10000, "_journal_mode": "WAL"},
	}))
	must(cfg.Set(database.ConnectionConfigPath+".main", container.Bag{database.ConfigFieldDialect: "main"}))

	// The migration feature applies the pending migrations of the
	// migrator "main" when the application boots: here the one creating
	// the flam_jobs table, provided below.
	must(cfg.Set(migration.BootConfigPath, true))
	must(cfg.Set(migration.MigratorConfigPath+".main", container.Bag{migration.ConfigFieldConnection: "main"}))

	must(cfg.Set(redis.ConnectionConfigPath+".default", container.Bag{factory.ConfigFieldDriver: mini.Driver}))
	must(cfg.Set(broker.BrokerConfigPath+".wakeup", container.Bag{
		factory.ConfigFieldDriver:   brokerredis.Driver,
		brokerredis.ConfigFieldMode: brokerredis.ModePubSub,
	}))
	must(cfg.Set(broker.BrokerConfigPath+".jobs", container.Bag{
		factory.ConfigFieldDriver:    brokerredis.Driver,
		brokerredis.ConfigFieldMode:  brokerredis.ModeStreams,
		brokerredis.ConfigFieldStart: brokerredis.StartAll,
		brokerredis.ConfigFieldBlock: "100ms",
	}))

	// The defaults of each driver, used by the queues leaving the field
	// out: the database queues use the connection "main", and the broker
	// queues the broker "jobs".
	must(cfg.Set(jobsdatabase.DefaultConnectionConfigPath, "main"))
	must(cfg.Set(jobsbroker.DefaultBrokerConfigPath, "jobs"))

	must(cfg.Set(jobs.QueueConfigPath+".reliable", container.Bag{
		factory.ConfigFieldDriver: jobsdatabase.Driver,
		// The table is created by the migration rather than by the queue,
		// as when the application user may not alter the schema.
		jobsdatabase.ConfigFieldMigrate: false,
		// A long poll: the wakeup notifications make the worker run a new
		// job at once anyway, the poll only catching the notifications
		// lost, as Pub/Sub may lose them.
		jobsdatabase.ConfigFieldPoll: "30s",
		// Enqueue, and Notify, publish a wakeup notification on the topic
		// "flam.jobs.reliable" of this broker, which the worker of every
		// process subscribes to, so that a job enqueued by a web process
		// runs at once on a worker process.
		jobsdatabase.ConfigFieldBroker: "wakeup",
	}))
	must(cfg.Set(jobs.QueueConfigPath+".fast", container.Bag{
		factory.ConfigFieldDriver:         jobsbroker.Driver,
		jobsbroker.ConfigFieldConcurrency: 4,
	}))

	a := app.New(cfg)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	// The bundle of pkg/flam/jobs/queues registers every queue driver, the
	// database and the broker ones; each queue picks its driver by its
	// driver field.
	for _, b := range []flam.IBundle{
		database.NewBundle(), dbstandard.NewBundle(), sqlite.NewBundle(), migration.NewBundle(),
		redis.NewBundle(), mini.NewBundle(), broker.NewBundle(), brokerredis.NewBundle(),
		jobs.NewBundle(), queues.NewBundle(),
		watchdog.NewBundle(),
	} {
		must(a.RegisterBundle(b))
	}

	// The migration creating the flam_jobs table, of the id "001_jobs" in
	// the group "main", the group of the migrator "main".
	must(a.Provide(func() flam.IMigration {
		return jobsdatabase.NewMigration("001_jobs", "main")
	}, dig.Group(migration.MigrationGroup)))
	out := make(ran, 10)
	must(a.Provide(func() flam.IJobHandler { return resizeHandler{out: out} }, dig.Group(jobs.HandlerGroup)))

	// Boot applies the migration, before anything uses the table.
	must(a.Boot())
	var (
		kennel   flam.IKennel
		reliable flam.IJobQueue
		fast     flam.IJobQueue
		conn     flam.IDatabaseConnection
	)
	must(a.Invoke(func(k flam.IKennel, q flam.IJobQueueFactory, conns flam.IDatabaseConnectionFactory) (err error) {
		kennel = k
		if reliable, err = q.Get("reliable"); err != nil {
			return err
		}
		if fast, err = q.Get("fast"); err != nil {
			return err
		}
		conn, err = conns.Get("main")
		return err
	}))
	fmt.Println("1. the migration created the job table:", conn.Migrator().HasTable(jobsdatabase.Table))
	fmt.Println("2. the kennel holds one worker per queue:", kennel.Available())

	go func() {
		ctx := context.Background()
		fmt.Println("3. enqueuing a job on each queue")
		started := time.Now()
		_, err := reliable.Enqueue(ctx, KindResize, "invoice.png")
		must(err)
		_, err = fast.Enqueue(ctx, KindResize, "avatar.png")
		must(err)
		for range 2 {
			select {
			case <-out:
			case <-time.After(timeout):
				log.Fatal("the jobs did not run in time")
			}
		}
		// Both ran well before the 30s poll of the database queue:
		// Enqueue wakes the worker of its own process directly, and,
		// through the wakeup broker, the workers of the other processes.
		fmt.Printf("   both ran within %dms, well before the 30s poll\n", time.Since(started).Milliseconds())
		if err := kennel.Close(); err != nil {
			log.Println("kennel close:", err)
		}
	}()
	must(a.Run())
	fmt.Println("4. the run returned: both workers stopped")
}

// must ends the program on an unexpected error, keeping the example
// focused on the feature rather than on error handling.
func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
