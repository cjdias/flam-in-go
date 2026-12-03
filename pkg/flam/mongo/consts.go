package mongo

import (
	"time"
)

// bundleId is the id of the bundle returned by [NewBundle].
const bundleId = "flam.mongo"

// Configuration path and container group of the connections.
const (
	// ConnectionConfigPath is the configuration path holding one connection
	// configuration per connection id, as read by the connection factory.
	ConnectionConfigPath = bundleId + ".connections"

	// ConnectionDefaultsConfigPath is the configuration path holding the
	// defaults of the fields of the connection drivers, one entry per driver,
	// set by their bundles.
	ConnectionDefaultsConfigPath = bundleId + ".defaults.connections"

	// ConnectionCreatorGroup is the container group the connection driver
	// bundles provide their [flam.IMongoConnectionCreator] in, collected by
	// the connection factory.
	ConnectionCreatorGroup = bundleId + ".connections.creator"
)

// DefaultCloseTimeout is the time a connection returned by
// [NewConnection] without close timeout waits, when closed, for its
// connections in use to be returned to its pool, before closing them.
const DefaultCloseTimeout = 10 * time.Second

// Context fields of the [*flam.Error] values returned by the mongo
// package.
const (
	// ErrorFieldID holds the id of a connection.
	ErrorFieldID = "id"
)
