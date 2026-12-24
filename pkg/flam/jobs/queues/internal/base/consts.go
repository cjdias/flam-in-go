package base

// Messages of the errors shared by the drivers.
const (
	// CreateMessage is the message of the errors returned by the creators.
	CreateMessage = "unable to create job queue"

	// EnqueueMessage is the message of the errors returned by Enqueue.
	EnqueueMessage = "unable to enqueue job"

	// RunMessage is the message of the errors returned by the Run method
	// of the workers.
	RunMessage = "unable to run job worker"

	// ExecuteMessage is the message of the errors failing an attempt.
	ExecuteMessage = "unable to run job"
)

// Defaults of the ids of a queue.
const (
	// ProcessPrefix prefixes the queue id in the default id of the worker
	// process of a queue.
	ProcessPrefix = "jobs-"

	// TopicPrefix prefixes the queue id in the default topic of a queue.
	TopicPrefix = "flam.jobs."
)
