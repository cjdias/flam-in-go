package memory

import "github.com/cjdias/flam-in-go/pkg/flam/ratelimit"

// bundleId is the id of the bundle returned by [NewBundle].
const bundleId = "flam.ratelimit.stores.memory"

const (
	// Id is the id of the store configured by the bundle returned from
	// [NewBundle].
	Id = "memory"

	// Driver is the driver name of the memory stores, held by the
	// [github.com/cjdias/flam-in-go/pkg/flam/factory.ConfigFieldDriver]
	// field of their configuration.
	Driver = "flam.ratelimit.stores.driver.memory"
)

// Configuration paths of the values taken by the fields missing from a
// store configuration.
const (
	// DefaultMaxKeysConfigPath is the path of the default of
	// [ConfigFieldMaxKeys], 10000 unless changed.
	DefaultMaxKeysConfigPath = ratelimit.StoreDefaultsConfigPath + ".memory.max_keys"
)

// Fields of a memory store configuration.
const (
	// ConfigFieldMaxKeys is the field holding the int maximum number of
	// buckets held, 1 or more.
	ConfigFieldMaxKeys = "max_keys"
)

// Context fields of the [*flam.Error] values returned by the creator,
// along with those of [github.com/cjdias/flam-in-go/pkg/flam/ratelimit].
const (
	// ErrorFieldField holds the name of an invalid configuration field.
	ErrorFieldField = "field"
)

// Defaults of the fields of a store configuration.
const (
	defaultMaxKeys = 10000
)
