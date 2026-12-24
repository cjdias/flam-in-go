// Command broker shows the broker job queue driver: jobs carried as the
// messages of a broker, here Redis Streams over miniredis, rather than
// stored in a database, trading the guarantees of the database queue for
// the throughput of the broker. It shows the options the driver refuses
// with jobs.ErrUnsupportedOption, the retries of a failing job, the dead
// jobs published on a dead topic, and the refusal of a broker that
// broadcasts, with ErrBroadcast.
//
// Run it from the root of the repository:
//
//	go run ./examples/jobs/broker
//
// It needs no external service: the Redis server is miniredis, started in
// the process by the "mini" redis connection driver. The example runs the
// worker of the queue itself, in a goroutine, rather than through the
// kennel of the watchdog, as explained in main.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/broker"
	brokerredis "github.com/cjdias/flam-in-go/pkg/flam/broker/brokers/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs"
	jobsbroker "github.com/cjdias/flam-in-go/pkg/flam/jobs/queues/broker"
	"github.com/cjdias/flam-in-go/pkg/flam/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections/mini"
)

// timeout bounds every wait of the example, so that a broken run fails
// rather than hanging.
const timeout = 10 * time.Second

// Thumbnail is the payload of the jobs of the example.
type Thumbnail struct {
	Image string `json:"image"`
	Width int    `json:"width"`
}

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

// handlers returns the handlers of the example, reporting the jobs they
// complete on the channel: "thumbnail.make" succeeds, while
// "thumbnail.corrupt" always fails, so that its job dies.
func handlers(done chan<- string) []flam.IJobHandler {
	return []flam.IJobHandler{
		handler{kind: "thumbnail.make", fn: func(_ context.Context, job flam.IJob) error {
			var t Thumbnail
			if err := job.Decode(&t); err != nil {
				return err
			}
			fmt.Printf("   made the %dpx thumbnail of %s (job %s)\n", t.Width, t.Image, job.Id())
			done <- job.Id()
			return nil
		}},
		handler{kind: "thumbnail.corrupt", fn: func(_ context.Context, job flam.IJob) error {
			fmt.Printf("   attempt %d of %d of job %s fails\n", job.Attempt(), job.MaxAttempts(), job.Id())
			return errors.New("corrupt image")
		}},
	}
}

func main() {
	// The configuration of the example. In YAML:
	//
	//	flam:
	//	  redis:
	//	    connections:
	//	      default: {driver: flam.redis.connections.driver.mini}
	//	  broker:
	//	    brokers:
	//	      jobs:   {driver: flam.broker.brokers.driver.redis, mode: streams, start: all, block: 100ms, claim_idle: 10s}
	//	      events: {driver: flam.broker.brokers.driver.redis, mode: pubsub}
	//	  jobs:
	//	    queues:
	//	      thumbnails:
	//	        driver: flam.jobs.queues.driver.broker
	//	        broker: jobs
	//	        concurrency: 2
	//	        backoff: 100ms
	//	        max_backoff: 1s
	//	        max_attempts: 3
	//	      broadcast: {driver: flam.jobs.queues.driver.broker, broker: events}
	cfg := container.Bag{}
	must(cfg.Set(redis.ConnectionConfigPath+".default", container.Bag{factory.ConfigFieldDriver: mini.Driver}))
	must(cfg.Set(broker.BrokerConfigPath+".jobs", container.Bag{
		factory.ConfigFieldDriver: brokerredis.Driver,
		// The broker of a job queue must deliver each message to one
		// subscription of a group, as Redis Streams do, so that each job
		// runs on one worker.
		brokerredis.ConfigFieldMode: brokerredis.ModeStreams,
		// The group reads the stream from its start, so that the jobs
		// enqueued before the worker subscribed are not missed.
		brokerredis.ConfigFieldStart: brokerredis.StartAll,
		brokerredis.ConfigFieldBlock: "100ms",
		// While the worker waits for the backoff of a failed job before
		// publishing its retry, the message of the attempt stays
		// unacknowledged: the broker must not deliver it again meanwhile,
		// so that its redelivery delay must exceed the backoff and the run
		// time of the jobs.
		brokerredis.ConfigFieldClaimIdle: "10s",
	}))
	must(cfg.Set(broker.BrokerConfigPath+".events", container.Bag{
		factory.ConfigFieldDriver:   brokerredis.Driver,
		brokerredis.ConfigFieldMode: brokerredis.ModePubSub,
	}))
	must(cfg.Set(jobs.QueueConfigPath+".thumbnails", container.Bag{
		factory.ConfigFieldDriver: jobsbroker.Driver,
		// The broker carrying the jobs, published on the topic
		// "flam.jobs.thumbnails" unless set by the topic field.
		jobsbroker.ConfigFieldBroker: "jobs",
		// The worker runs two jobs at once, each with its own subscription.
		jobsbroker.ConfigFieldConcurrency: 2,
		// A failed attempt is published again after the backoff, doubled
		// at each attempt up to max_backoff, its attempt counted.
		jobsbroker.ConfigFieldBackoff:     "100ms",
		jobsbroker.ConfigFieldMaxBackoff:  "1s",
		jobsbroker.ConfigFieldMaxAttempts: 3,
		// The dead jobs are published on the dead topic, the topic of the
		// jobs followed by ".dead" unless set; "" drops them once logged.
	}))
	// A queue over a broker that broadcasts, which the driver refuses, as
	// every worker would run every job.
	must(cfg.Set(jobs.QueueConfigPath+".broadcast", container.Bag{
		factory.ConfigFieldDriver:    jobsbroker.Driver,
		jobsbroker.ConfigFieldBroker: "events",
	}))

	a := app.New(cfg)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()
	// The jobs bundle provides the workers of every configured queue in
	// the process group of the watchdog, creating every queue when the
	// kennel is created: the "broadcast" queue, which cannot be created,
	// would fail the kennel. The example thus registers no watchdog
	// bundle, and runs the worker of its queue itself.
	for _, b := range []flam.IBundle{
		redis.NewBundle(), mini.NewBundle(), broker.NewBundle(), brokerredis.NewBundle(),
		jobs.NewBundle(), jobsbroker.NewBundle(),
	} {
		must(a.RegisterBundle(b))
	}
	done := make(chan string, 10)
	for _, h := range handlers(done) {
		must(a.Provide(func() flam.IJobHandler { return h }, dig.Group(jobs.HandlerGroup)))
	}
	must(a.Boot())

	var (
		queues flam.IJobQueueFactory
		jobsB  flam.IBroker
	)
	must(a.Invoke(func(q flam.IJobQueueFactory, brokers flam.IBrokerFactory) (err error) {
		queues = q
		jobsB, err = brokers.Get("jobs")
		return err
	}))
	ctx := context.Background()

	// The broker queue driver refuses a broker that broadcasts, or that
	// cannot tell whether it does, with jobsbroker.ErrBroadcast.
	_, err := queues.Get("broadcast")
	fmt.Println("1. the queue over a Pub/Sub broker fails with ErrBroadcast:", errors.Is(err, jobsbroker.ErrBroadcast))

	queue, err := queues.Get("thumbnails")
	must(err)

	// The options a broker cannot honour fail Enqueue with
	// jobs.ErrUnsupportedOption: a delay or a run time, as the broker
	// runs each job once received, a deduplication key, as it keeps no
	// key, and a transaction (jobs.WithTx), as it takes no part in one.
	fmt.Println("2. the options the broker queue refuses")
	for _, option := range []struct {
		name string
		opt  flam.JobOption
	}{
		{"WithDelay", jobs.WithDelay(time.Minute)},
		{"WithRunAt", jobs.WithRunAt(time.Now().Add(time.Minute))},
		{"WithKey", jobs.WithKey("thumb-1")},
	} {
		_, err := queue.Enqueue(ctx, "thumbnail.make", Thumbnail{Image: "a.png", Width: 64}, option.opt)
		fmt.Printf("   %s: ErrUnsupportedOption = %v\n", option.name, errors.Is(err, jobs.ErrUnsupportedOption))
	}

	// The dead jobs are published on the dead topic, as JSON messages
	// holding the job and its last error: an application may store them,
	// or alert on them. Here a subscription of the jobs broker reports
	// them.
	dead := make(chan flam.IBrokerMessage, 1)
	sub, err := jobsB.Subscribe(ctx, "flam.jobs.thumbnails.dead", func(_ context.Context, msg flam.IBrokerMessage) error {
		dead <- msg
		return nil
	})
	must(err)
	defer func() { _ = sub.Close() }()

	// The worker of the queue, run in a goroutine until its context is
	// cancelled. Through the kennel, the same process runs with the
	// application, under the id "jobs-thumbnails".
	worker := queue.Worker()
	workerCtx, stop := context.WithCancel(ctx)
	stopped := make(chan error, 1)
	go func() { stopped <- worker.Run(workerCtx) }()
	fmt.Println("3. the worker", worker.Id(), "runs")

	// Enqueue publishes the job on the broker, and returns its id, made by
	// the queue as no database gives one.
	fmt.Println("4. enqueuing two jobs that succeed and one that fails")
	for _, width := range []int{64, 256} {
		_, err := queue.Enqueue(ctx, "thumbnail.make", Thumbnail{Image: "cat.png", Width: width})
		must(err)
	}
	// WithMaxAttempts is honoured by the broker queue.
	_, err = queue.Enqueue(ctx, "thumbnail.corrupt", Thumbnail{Image: "broken.png", Width: 64}, jobs.WithMaxAttempts(2))
	must(err)
	for range 2 {
		select {
		case <-done:
		case <-time.After(timeout):
			log.Fatal("the jobs did not run in time")
		}
	}
	select {
	case msg := <-dead:
		fmt.Printf("5. the dead job was published on %s:\n   %s\n", msg.Topic(), msg.Payload())
	case <-time.After(timeout):
		log.Fatal("the dead job was not published in time")
	}

	// Cancelling the context stops the worker: it waits for the jobs
	// under way, up to its stop_timeout, and its Run returns.
	stop()
	must(<-stopped)
	fmt.Println("6. the worker stopped")
}

// must ends the program on an unexpected error, keeping the example
// focused on the feature rather than on error handling.
func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
