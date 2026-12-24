package outbox

// bundleId is the id of the bundle returned by [NewBundle].
const bundleId = "flam.outbox"

// Configuration paths and container groups of the relays.
const (
	// RelayConfigPath is the configuration path holding one relay
	// configuration per relay id, as read by the relay factory.
	RelayConfigPath = bundleId + ".relays"

	// RelayDefaultsConfigPath is the configuration path holding the
	// defaults of the fields of the relay drivers, one entry per driver.
	RelayDefaultsConfigPath = bundleId + ".defaults.relays"

	// RelayCreatorGroup is the container group the relay driver bundles
	// provide their [flam.IOutboxRelayCreator] in, collected by the relay
	// factory.
	RelayCreatorGroup = bundleId + ".relays.creator"
)

// LogChannel is the channel of the entries the relays of every driver
// log, when the container provides a [flam.ILogger].
const LogChannel = "flam.outbox"

// Context fields of the [*flam.Error] values returned by the outbox
// drivers, and of the entries their relays log.
const (
	// ErrorFieldID holds the id of a relay.
	ErrorFieldID = "id"

	// ErrorFieldBroker holds the id of the broker of a relay.
	ErrorFieldBroker = "broker"

	// ErrorFieldTopic holds the topic of a message.
	ErrorFieldTopic = "topic"

	// ErrorFieldMessage holds the id of a message.
	ErrorFieldMessage = "message"
)
