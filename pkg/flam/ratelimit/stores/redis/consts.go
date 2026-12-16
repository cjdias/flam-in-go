package redis

import "github.com/cjdias/flam-in-go/pkg/flam/ratelimit"

// bundleId is the id of the bundle returned by [NewBundle].
const bundleId = "flam.ratelimit.stores.redis"

// Configuration paths of the values taken by the fields missing from a
// store configuration.
const (
	// DefaultConnectionConfigPath is the path of the default of
	// [ConfigFieldConnection], "default" unless set.
	DefaultConnectionConfigPath = ratelimit.StoreDefaultsConfigPath + ".redis.connection"

	// DefaultPrefixConfigPath is the path of the default of
	// [ConfigFieldPrefix], "ratelimit:" unless set.
	DefaultPrefixConfigPath = ratelimit.StoreDefaultsConfigPath + ".redis.prefix"
)

// Driver is the driver name of the redis stores, held by the
// [github.com/cjdias/flam-in-go/pkg/flam/factory.ConfigFieldDriver] field
// of their configuration.
const Driver = "flam.ratelimit.stores.driver.redis"

// Fields of a redis store configuration.
const (
	// ConfigFieldConnection is the field holding the id of the redis
	// connection of the store, in the
	// [github.com/cjdias/flam-in-go/pkg/flam.IRedisConnectionFactory].
	ConfigFieldConnection = "connection"

	// ConfigFieldPrefix is the field holding the prefix of the Redis keys
	// of the buckets, which may be empty.
	ConfigFieldPrefix = "prefix"
)

// Context fields of the [*flam.Error] values returned by the creator,
// along with those of [github.com/cjdias/flam-in-go/pkg/flam/ratelimit].
const (
	// ErrorFieldField holds the name of an invalid configuration field.
	ErrorFieldField = "field"

	// ErrorFieldConnection holds the id of the redis connection.
	ErrorFieldConnection = "connection"
)

// Defaults of the fields of a store configuration.
const (
	defaultConnection = "default"
	defaultPrefix     = "ratelimit:"
)
