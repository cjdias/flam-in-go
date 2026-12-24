package database

import (
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam/jobs"
)

// bundleId is the id of the bundle returned by [NewBundle].
const bundleId = "flam.jobs.queues.database"

// Configuration paths of the values taken by the fields missing from a
// queue configuration.
const (
	// DefaultConnectionConfigPath is the path of the default of
	// [ConfigFieldConnection], unset unless configured.
	DefaultConnectionConfigPath = jobs.QueueDefaultsConfigPath + ".database.connection"

	// DefaultPollConfigPath is the path of the default of
	// [ConfigFieldPoll], 1s unless configured.
	DefaultPollConfigPath = jobs.QueueDefaultsConfigPath + ".database.poll"

	// DefaultConcurrencyConfigPath is the path of the default of
	// [ConfigFieldConcurrency], 1 unless configured.
	DefaultConcurrencyConfigPath = jobs.QueueDefaultsConfigPath + ".database.concurrency"

	// DefaultLeaseConfigPath is the path of the default of
	// [ConfigFieldLease], 5m unless configured.
	DefaultLeaseConfigPath = jobs.QueueDefaultsConfigPath + ".database.lease"

	// DefaultBackoffConfigPath is the path of the default of
	// [ConfigFieldBackoff], 1s unless configured.
	DefaultBackoffConfigPath = jobs.QueueDefaultsConfigPath + ".database.backoff"

	// DefaultMaxBackoffConfigPath is the path of the default of
	// [ConfigFieldMaxBackoff], 1h unless configured.
	DefaultMaxBackoffConfigPath = jobs.QueueDefaultsConfigPath + ".database.max_backoff"

	// DefaultMaxAttemptsConfigPath is the path of the default of
	// [ConfigFieldMaxAttempts], 5 unless configured.
	DefaultMaxAttemptsConfigPath = jobs.QueueDefaultsConfigPath + ".database.max_attempts"

	// DefaultRetentionConfigPath is the path of the default of
	// [ConfigFieldRetention], 24h unless configured.
	DefaultRetentionConfigPath = jobs.QueueDefaultsConfigPath + ".database.retention"

	// DefaultCleanupConfigPath is the path of the default of
	// [ConfigFieldCleanup], 1m unless configured.
	DefaultCleanupConfigPath = jobs.QueueDefaultsConfigPath + ".database.cleanup"

	// DefaultStopTimeoutConfigPath is the path of the default of
	// [ConfigFieldStopTimeout], 30s unless configured.
	DefaultStopTimeoutConfigPath = jobs.QueueDefaultsConfigPath + ".database.stop_timeout"

	// DefaultLockingConfigPath is the path of the default of
	// [ConfigFieldLocking], [LockingAuto] unless configured.
	DefaultLockingConfigPath = jobs.QueueDefaultsConfigPath + ".database.locking"

	// DefaultMigrateConfigPath is the path of the default of
	// [ConfigFieldMigrate], true unless configured.
	DefaultMigrateConfigPath = jobs.QueueDefaultsConfigPath + ".database.migrate"

	// DefaultBrokerConfigPath is the path of the default of
	// [ConfigFieldBroker], none unless configured.
	DefaultBrokerConfigPath = jobs.QueueDefaultsConfigPath + ".database.broker"
)

// Driver is the driver name of the database queues, held by the
// [github.com/cjdias/flam-in-go/pkg/flam/factory.ConfigFieldDriver] field
// of their configuration.
const Driver = "flam.jobs.queues.driver.database"

// Fields of a database queue configuration.
const (
	// ConfigFieldConnection is the field holding the id of the database
	// connection of the queue, in the
	// [github.com/cjdias/flam-in-go/pkg/flam.IDatabaseConnectionFactory],
	// a non-empty string.
	ConfigFieldConnection = "connection"

	// ConfigFieldProcess is the field holding the id of the worker process
	// of the queue, in the kennel, "jobs-" followed by the queue id unless
	// set.
	ConfigFieldProcess = "process"

	// ConfigFieldPoll is the field holding the delay between two polls of
	// an idle worker, a positive duration such as "1s".
	ConfigFieldPoll = "poll"

	// ConfigFieldConcurrency is the field holding the number of jobs a
	// worker runs at once, 1 or more.
	ConfigFieldConcurrency = "concurrency"

	// ConfigFieldLease is the field holding the time a worker holds a job
	// it claimed, a positive duration: the worker renews it every third of
	// it while the handler of the job runs, so that a job may run longer,
	// and once elapsed without renewal, as when the worker crashed, the
	// job is claimed again. It bounds the time a crashed job waits to run
	// again, and must exceed the delay a renewal may take.
	ConfigFieldLease = "lease"

	// ConfigFieldBackoff is the field holding the delay before the first
	// retry of a failed job, a duration doubled at each following retry.
	ConfigFieldBackoff = "backoff"

	// ConfigFieldMaxBackoff is the field holding the maximum delay before
	// the retry of a failed job, a duration.
	ConfigFieldMaxBackoff = "max_backoff"

	// ConfigFieldMaxAttempts is the field holding the number of attempts
	// of the jobs enqueued without one, 1 or more.
	ConfigFieldMaxAttempts = "max_attempts"

	// ConfigFieldRetention is the field holding the time the completed
	// jobs are kept for, keeping their deduplication keys, a duration, 0
	// deleting a job once completed.
	ConfigFieldRetention = "retention"

	// ConfigFieldCleanup is the field holding the delay between two
	// deletions of the completed jobs past their retention, a positive
	// duration.
	ConfigFieldCleanup = "cleanup"

	// ConfigFieldStopTimeout is the field holding the time the jobs
	// running when the worker stops are given to end before their context
	// is done, a duration, a job failing then being released, pending
	// again with its attempt not counted.
	ConfigFieldStopTimeout = "stop_timeout"

	// ConfigFieldLocking is the field holding how a worker locks the job
	// it claims, [LockingAuto], [LockingSkipLocked] or [LockingNone].
	ConfigFieldLocking = "locking"

	// ConfigFieldMigrate is the field holding whether the queue creates or
	// updates the [Table] table of its database when created, a bool.
	ConfigFieldMigrate = "migrate"

	// ConfigFieldBroker is the field holding the id of the broker, in the
	// [github.com/cjdias/flam-in-go/pkg/flam.IBrokerFactory], on which
	// Enqueue publishes a wakeup notification that the worker subscribes
	// to, so that it runs a new job before its next poll, "" for none.
	ConfigFieldBroker = "broker"

	// ConfigFieldTopic is the field holding the topic of the wakeup
	// notifications, "flam.jobs." followed by the queue id unless set.
	ConfigFieldTopic = "topic"
)

// Values of the [ConfigFieldLocking] field.
const (
	// LockingAuto claims with [LockingSkipLocked] on PostgreSQL, and on
	// the MySQL servers supporting it, MySQL 8.0.1 or later and MariaDB
	// 10.6 or later, as told by the version the queue reads once when
	// created, and with [LockingNone] on the other databases, such as
	// SQLite, older MySQL or MariaDB servers, or a server whose version
	// cannot be read.
	LockingAuto = "auto"

	// LockingSkipLocked selects the jobs to claim with
	// "FOR UPDATE SKIP LOCKED", in the transaction claiming them, so that
	// concurrent workers select different jobs. The database must support
	// it, as MySQL before 8.0.1 and MariaDB before 10.6 do not, failing
	// every claim.
	LockingSkipLocked = "skip_locked"

	// LockingNone selects the jobs to claim without lock, the claim being
	// a conditional update of the jobs that leaves out the ones another
	// worker claimed first, the worker then selecting others.
	LockingNone = "none"
)

// Table is the name of the table holding the jobs of every queue.
const Table = "flam_jobs"

// States of a job, held by the state column of [Table].
const (
	// StatePending is the state of a job waiting to run.
	StatePending = "pending"

	// StateRunning is the state of a job claimed by a worker.
	StateRunning = "running"

	// StateDone is the state of a completed job, kept for the retention.
	StateDone = "done"

	// StateDead is the state of a job that ran out of attempts, kept until
	// deleted by the application.
	StateDead = "dead"
)

// Context fields of the [*flam.Error] values returned by the creator and
// logged by the queues, along with those of
// [github.com/cjdias/flam-in-go/pkg/flam/jobs].
const (
	// ErrorFieldField holds the name of an invalid configuration field.
	ErrorFieldField = "field"

	// ErrorFieldConnection holds the id of the database connection.
	ErrorFieldConnection = "connection"

	// ErrorFieldBroker holds the id of the wakeup broker.
	ErrorFieldBroker = "broker"
)

// Defaults of the fields of a queue configuration.
const (
	defaultConnection  = ""
	defaultPoll        = time.Second
	defaultConcurrency = 1
	defaultLease       = 5 * time.Minute
	defaultBackoff     = time.Second
	defaultMaxBackoff  = time.Hour
	defaultMaxAttempts = 5
	defaultRetention   = 24 * time.Hour
	defaultCleanup     = time.Minute
	defaultStopTimeout = 30 * time.Second
	defaultLocking     = LockingAuto
	defaultMigrate     = true
	defaultBroker      = ""
)
