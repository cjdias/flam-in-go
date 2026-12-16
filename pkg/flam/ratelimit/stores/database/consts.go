package database

import (
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
)

// bundleId is the id of the bundle returned by [NewBundle].
const bundleId = "flam.ratelimit.stores.database"

// Configuration paths of the values taken by the fields missing from a
// store configuration.
const (
	// DefaultConnectionConfigPath is the path of the default of
	// [ConfigFieldConnection], unset unless configured.
	DefaultConnectionConfigPath = ratelimit.StoreDefaultsConfigPath + ".database.connection"

	// DefaultMigrateConfigPath is the path of the default of
	// [ConfigFieldMigrate], true unless configured.
	DefaultMigrateConfigPath = ratelimit.StoreDefaultsConfigPath + ".database.migrate"

	// DefaultCleanupConfigPath is the path of the default of
	// [ConfigFieldCleanup], 1m unless configured.
	DefaultCleanupConfigPath = ratelimit.StoreDefaultsConfigPath + ".database.cleanup"
)

// Driver is the driver name of the database stores, held by the
// [github.com/cjdias/flam-in-go/pkg/flam/factory.ConfigFieldDriver] field
// of their configuration.
const Driver = "flam.ratelimit.stores.driver.database"

// Fields of a database store configuration.
const (
	// ConfigFieldConnection is the field holding the id of the database
	// connection of the store, in the
	// [github.com/cjdias/flam-in-go/pkg/flam.IDatabaseConnectionFactory],
	// a non-empty string.
	ConfigFieldConnection = "connection"

	// ConfigFieldMigrate is the field holding whether the store creates or
	// updates the [Table] table of its database when created, a bool.
	ConfigFieldMigrate = "migrate"

	// ConfigFieldCleanup is the field holding how often a take deletes the
	// rows of the buckets full again, a [time.Duration] or a string such
	// as "1m", of more than 0.
	ConfigFieldCleanup = "cleanup"
)

// Table is the name of the table holding the buckets of every store.
const Table = "flam_rate_limits"

// Context fields of the [*flam.Error] values returned by the creator,
// along with those of [github.com/cjdias/flam-in-go/pkg/flam/ratelimit].
const (
	// ErrorFieldField holds the name of an invalid configuration field.
	ErrorFieldField = "field"

	// ErrorFieldConnection holds the id of the database connection.
	ErrorFieldConnection = "connection"
)

// Defaults of the fields of a store configuration.
const (
	defaultConnection = ""
	defaultMigrate    = true
	defaultCleanup    = time.Minute
)

// backendMaxAttempts is the number of times a take tries to update, read
// and insert the row of its bucket, while other takes change it in
// between, before failing.
const backendMaxAttempts = 10

// Ids of the rows of the buckets.
const (
	// backendMaxIDLength is the length of the id column of [Row].
	backendMaxIDLength = 191

	// backendHashPrefix is the prefix of the ids of the keys too long for
	// the id column, followed by their hash.
	backendHashPrefix = "sha256:"
)
