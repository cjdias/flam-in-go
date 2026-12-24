// Package jobs is the background job feature: the bundle returned from
// [NewBundle] provides the
// [github.com/cjdias/flam-in-go/pkg/flam.IJobQueueFactory] of an
// application, which creates the queues described by the configuration at
// [QueueConfigPath], and the workers of the queues, run by the kennel of
// [github.com/cjdias/flam-in-go/pkg/flam/watchdog]:
//
//	flam:
//	  jobs:
//	    queues:
//	      default:    {driver: flam.jobs.queues.driver.database, connection: main, concurrency: 4}
//	      thumbnails: {driver: flam.jobs.queues.driver.broker, broker: jobs, concurrency: 8}
//
// The queue drivers are the sub packages of
// [github.com/cjdias/flam-in-go/pkg/flam/jobs/queues]: database, storing
// the jobs in a table of a database connection, with transactional
// enqueuing, deduplication keys, delays and dead jobs kept for inspection,
// and broker, carrying them as the messages of a broker, refusing the
// options it cannot honour with the error wrapping [ErrUnsupportedOption].
//
// The application enqueues a job by kind, with a payload encoded as JSON,
// and options such as [WithDelay], [WithMaxAttempts], [WithKey] or
// [WithTx]:
//
//	id, err := queue.Enqueue(ctx, "mail.welcome", Welcome{UserId: 7}, jobs.WithDelay(time.Minute))
//
// and provides a [github.com/cjdias/flam-in-go/pkg/flam.IJobHandler] per
// kind in the [HandlerGroup] container group. The worker of a queue, its
// Worker method, is a process of the kennel, provided in its process group
// under the id "jobs-" followed by the queue id, unless set by the
// process field of the queue, running up to the concurrency of the queue
// at once. A job whose handler fails, panics, or of a kind no handler
// handles, is retried after a backoff, doubled at each attempt, until it
// ran its maximum number of attempts, after which it is dead, as its
// driver tells. The failures of the workers are logged on [LogChannel]
// when the container provides a
// [github.com/cjdias/flam-in-go/pkg/flam.ILogger].
package jobs
