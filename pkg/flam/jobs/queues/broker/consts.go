package broker

import (
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam/jobs"
)

// bundleId is the id of the bundle returned by [NewBundle].
const bundleId = "flam.jobs.queues.broker"

// Configuration paths of the values taken by the fields missing from a
// queue configuration.
const (
	// DefaultBrokerConfigPath is the path of the default of
	// [ConfigFieldBroker], unset unless configured.
	DefaultBrokerConfigPath = jobs.QueueDefaultsConfigPath + ".broker.broker"

	// DefaultConcurrencyConfigPath is the path of the default of
	// [ConfigFieldConcurrency], 1 unless configured.
	DefaultConcurrencyConfigPath = jobs.QueueDefaultsConfigPath + ".broker.concurrency"

	// DefaultBackoffConfigPath is the path of the default of
	// [ConfigFieldBackoff], 1s unless configured.
	DefaultBackoffConfigPath = jobs.QueueDefaultsConfigPath + ".broker.backoff"

	// DefaultMaxBackoffConfigPath is the path of the default of
	// [ConfigFieldMaxBackoff], 30s unless configured.
	DefaultMaxBackoffConfigPath = jobs.QueueDefaultsConfigPath + ".broker.max_backoff"

	// DefaultMaxAttemptsConfigPath is the path of the default of
	// [ConfigFieldMaxAttempts], 5 unless configured.
	DefaultMaxAttemptsConfigPath = jobs.QueueDefaultsConfigPath + ".broker.max_attempts"

	// DefaultStopTimeoutConfigPath is the path of the default of
	// [ConfigFieldStopTimeout], 30s unless configured.
	DefaultStopTimeoutConfigPath = jobs.QueueDefaultsConfigPath + ".broker.stop_timeout"
)

// Driver is the driver name of the broker queues, held by the
// [github.com/cjdias/flam-in-go/pkg/flam/factory.ConfigFieldDriver] field
// of their configuration.
const Driver = "flam.jobs.queues.driver.broker"

// Fields of a broker queue configuration.
const (
	// ConfigFieldBroker is the field holding the id of the broker of the
	// queue, in the
	// [github.com/cjdias/flam-in-go/pkg/flam.IBrokerFactory], a non-empty
	// string.
	ConfigFieldBroker = "broker"

	// ConfigFieldTopic is the field holding the topic the jobs are
	// published on, "flam.jobs." followed by the queue id unless set.
	ConfigFieldTopic = "topic"

	// ConfigFieldDeadTopic is the field holding the topic the dead jobs
	// are published on, the topic of the jobs followed by ".dead" unless
	// set, "" dropping them once logged.
	ConfigFieldDeadTopic = "dead_topic"

	// ConfigFieldProcess is the field holding the id of the worker process
	// of the queue, in the kennel, "jobs-" followed by the queue id unless
	// set.
	ConfigFieldProcess = "process"

	// ConfigFieldConcurrency is the field holding the number of jobs a
	// worker runs at once, 1 or more, each with its own subscription.
	ConfigFieldConcurrency = "concurrency"

	// ConfigFieldBackoff is the field holding the delay before the first
	// retry of a failed job, a duration doubled at each following retry.
	ConfigFieldBackoff = "backoff"

	// ConfigFieldMaxBackoff is the field holding the maximum delay before
	// the retry of a failed job, a duration, to keep under the redelivery
	// delay of the broker.
	ConfigFieldMaxBackoff = "max_backoff"

	// ConfigFieldMaxAttempts is the field holding the number of attempts
	// of the jobs enqueued without one, 1 or more.
	ConfigFieldMaxAttempts = "max_attempts"

	// ConfigFieldStopTimeout is the field holding the time the jobs
	// running when the worker stops are given to end before their context
	// is done, a duration, a job failing then being left to the broker.
	ConfigFieldStopTimeout = "stop_timeout"
)

// Context fields of the [*flam.Error] values returned by the creator and
// logged by the workers, along with those of
// [github.com/cjdias/flam-in-go/pkg/flam/jobs].
const (
	// ErrorFieldField holds the name of an invalid configuration field.
	ErrorFieldField = "field"

	// ErrorFieldBroker holds the id of the broker of a queue.
	ErrorFieldBroker = "broker"

	// ErrorFieldMessage holds the id of a broker message, "" when its
	// broker gives none.
	ErrorFieldMessage = "message"
)

// Defaults of the fields of a queue configuration.
const (
	defaultBroker      = ""
	defaultConcurrency = 1
	defaultBackoff     = time.Second
	defaultMaxAttempts = 5
	defaultStopTimeout = 30 * time.Second

	// defaultMaxBackoff is shorter than the one of the database queues, as
	// the worker holds the message of the job, unacknowledged, while it
	// waits before publishing its retry.
	defaultMaxBackoff = 30 * time.Second

	// deadTopicSuffix follows the job topic in the default dead topic.
	deadTopicSuffix = ".dead"
)
