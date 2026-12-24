// Package broker is the job queue driver of the brokers: its queues store
// nothing in a database, publishing their jobs, as JSON messages, on the
// [ConfigFieldTopic] of a broker of the
// [github.com/cjdias/flam-in-go/pkg/flam.IBrokerFactory], named by its id
// in their [ConfigFieldBroker] field, or its default, and their workers
// run the jobs they receive, trading the guarantees of the database queues
// for the throughput of the broker:
//
//	flam:
//	  jobs:
//	    queues:
//	      thumbnails: {driver: flam.jobs.queues.driver.broker, broker: jobs, concurrency: 8}
//
// Enqueue refuses, with the error wrapping [jobs.ErrUnsupportedOption],
// the options a broker cannot honour: [jobs.WithTx], as a broker takes no
// part in the transaction of the caller, [jobs.WithKey], as it keeps no
// key, and [jobs.WithRunAt] or a positive [jobs.WithDelay], as it runs
// each job once received. The jobs are not stored, so that they cannot be
// queried, and the dead ones are published on [ConfigFieldDeadTopic]
// rather than kept.
//
// The broker must deliver each message to one subscription of a group,
// as the Redis Streams, JetStream, Kafka and queue group NATS brokers do:
// the creator refuses, with the error wrapping [ErrBroadcast], a broker
// that broadcasts, or that cannot tell, as every worker would then run
// every job. The delivery guarantees are those of the broker: a job is run
// at least once with an at least once broker, its handler having to be
// idempotent, and at most once with core NATS.
//
// The worker subscribes to the topic once per job it runs at once, up to
// [ConfigFieldConcurrency], each subscription being a process of
// [github.com/cjdias/flam-in-go/pkg/flam/broker.NewProcess], which
// subscribes again after a failure. A job whose handler returns nil
// completes, its message being acknowledged. A failed attempt is retried
// by publishing the job again, its attempt counted, after the backoff of
// [ConfigFieldBackoff], doubled at each attempt up to
// [ConfigFieldMaxBackoff], 30s unless set: as the message of the attempt
// stays unacknowledged during the backoff, the redelivery delay of the
// broker, such as the ack_wait of JetStream or the claim_idle of Redis
// Streams, must exceed the backoff and the run time of the jobs, or the
// broker delivers the job again meanwhile. A job out of attempts is dead,
// logged and published on the dead topic. A retry or a dead job that
// cannot be published, a job under way once the worker stops and its
// [ConfigFieldStopTimeout] elapses, and a job received while the worker
// stops, are left unacknowledged, for the broker to deliver them again,
// their attempt being then not counted. A message that is no job is
// logged and acknowledged. Closing a queue leaves its broker open, as the
// broker factory owns it.
package broker
