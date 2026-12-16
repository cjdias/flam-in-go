package ratelimit

import "time"

// bundleId is the id of the bundle returned by [NewBundle].
const bundleId = "flam.ratelimit"

// Configuration path and container group of the stores.
const (
	// StoreConfigPath is the configuration path holding one store
	// configuration per store id, as read by the store factory.
	StoreConfigPath = bundleId + ".stores"

	// StoreDefaultsConfigPath is the configuration path holding the
	// defaults of the fields of the store drivers, one entry per driver,
	// set by their bundles.
	StoreDefaultsConfigPath = bundleId + ".defaults.stores"

	// StoreCreatorGroup is the container group the store driver bundles
	// provide their [flam.IRateLimitStoreCreator] in, collected by the
	// store factory.
	StoreCreatorGroup = bundleId + ".stores.creator"
)

// Context fields of the [*flam.Error] values returned by the stores of
// every driver.
const (
	// ErrorFieldID holds the id of the store.
	ErrorFieldID = "id"

	// ErrorFieldKey holds the key of the bucket.
	ErrorFieldKey = "key"
)

// MaxRefill is the longest time a bucket may take to refill from empty,
// its burst times the interval between two tokens: a store fails to take under a longer one with
// [ErrInvalidLimit], so that the time a bucket is full again is always
// within a century of now.
const MaxRefill = 100 * 365 * 24 * time.Hour
