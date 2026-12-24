package jobs

// bundleId is the id of the bundle returned by [NewBundle].
const bundleId = "flam.jobs"

// Configuration paths and container groups of the queues and the handlers.
const (
	// QueueConfigPath is the configuration path holding one queue
	// configuration per queue id, as read by the queue factory.
	QueueConfigPath = bundleId + ".queues"

	// QueueDefaultsConfigPath is the configuration path holding the
	// defaults of the fields of the queue drivers, one entry per driver.
	QueueDefaultsConfigPath = bundleId + ".defaults.queues"

	// QueueCreatorGroup is the container group the queue driver bundles
	// provide their [flam.IJobQueueCreator] in, collected by the queue
	// factory.
	QueueCreatorGroup = bundleId + ".queues.creator"

	// HandlerGroup is the container group the application provides its
	// [flam.IJobHandler] values in, each worker running the jobs of their
	// kinds.
	HandlerGroup = bundleId + ".handlers"
)

// LogChannel is the channel of the entries the workers of every driver
// log, when the container provides a [flam.ILogger].
const LogChannel = "flam.jobs"

// Context fields of the [*flam.Error] values returned by the queues of
// every driver, and of the entries their workers log.
const (
	// ErrorFieldID holds the id of a queue.
	ErrorFieldID = "id"

	// ErrorFieldKind holds the kind of a job or of a handler.
	ErrorFieldKind = "kind"

	// ErrorFieldJob holds the id of a job.
	ErrorFieldJob = "job"

	// ErrorFieldAttempt holds the number of an attempt of a job.
	ErrorFieldAttempt = "attempt"

	// ErrorFieldPanic holds the value a handler panicked with.
	ErrorFieldPanic = "panic"

	// ErrorFieldStack holds the stack trace of the goroutine of a handler
	// when it panicked, as a string.
	ErrorFieldStack = "stack"
)
