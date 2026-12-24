package base

// Messages of the errors shared by the drivers.
const (
	// CreateMessage is the message of the errors returned by the creators.
	CreateMessage = "unable to create outbox relay"

	// AddMessage is the message of the errors returned by the Add
	// functions.
	AddMessage = "unable to add outbox message"

	// RunMessage is the message of the errors returned by the Run method
	// of the processes.
	RunMessage = "unable to run outbox relay"

	// PublishMessage is the message of the errors failing the publication
	// of a message.
	PublishMessage = "unable to publish outbox message"
)

// ProcessPrefix prefixes the relay id in the default id of the process of
// a relay.
const ProcessPrefix = "outbox-"
