package ratelimit

import "github.com/cjdias/flam-in-go/pkg/flam/rest"

// bundleId is the id of the bundle returned by [NewBundle].
const bundleId = "flam.rest.middlewares.ratelimit"

// Configuration paths of the values taken by the fields missing from a
// middleware configuration.
const (
	// DefaultRateConfigPath is the path of the default of
	// [ConfigFieldRate], 10 unless changed.
	DefaultRateConfigPath = rest.MiddlewareDefaultsConfigPath + ".ratelimit.rate"

	// DefaultBurstConfigPath is the path of the default of
	// [ConfigFieldBurst], 20 unless changed.
	DefaultBurstConfigPath = rest.MiddlewareDefaultsConfigPath + ".ratelimit.burst"

	// DefaultStoreConfigPath is the path of the default of
	// [ConfigFieldStore], "memory" unless changed.
	DefaultStoreConfigPath = rest.MiddlewareDefaultsConfigPath + ".ratelimit.store"

	// DefaultFailOpenConfigPath is the path of the default of
	// [ConfigFieldFailOpen], false unless changed.
	DefaultFailOpenConfigPath = rest.MiddlewareDefaultsConfigPath + ".ratelimit.fail_open"

	// DefaultTrustedProxyHeaderConfigPath is the path of the default of
	// [ConfigFieldTrustedProxyHeader], empty unless changed.
	DefaultTrustedProxyHeaderConfigPath = rest.MiddlewareDefaultsConfigPath + ".ratelimit.trusted_proxy_header"

	// DefaultIPv6PrefixConfigPath is the path of the default of
	// [ConfigFieldIPv6Prefix], 64 unless changed.
	DefaultIPv6PrefixConfigPath = rest.MiddlewareDefaultsConfigPath + ".ratelimit.ipv6_prefix"
)

const (
	// Id is the id of the middleware configured by the bundle returned
	// from [NewBundle].
	Id = "ratelimit"

	// Driver is the driver name of the ratelimit middlewares, held by the
	// [github.com/cjdias/flam-in-go/pkg/flam/factory.ConfigFieldDriver]
	// field of their configuration.
	Driver = "flam.rest.middlewares.driver.ratelimit"
)

// Fields of a ratelimit middleware configuration.
const (
	// ConfigFieldRate is the field holding the number of tokens put back
	// in a bucket per second, a finite float64 or a whole number, over 0,
	// a bucket taking at most
	// [github.com/cjdias/flam-in-go/pkg/flam/ratelimit.MaxRefill] to
	// refill.
	ConfigFieldRate = "rate"

	// ConfigFieldBurst is the field holding the int number of tokens of a
	// full bucket, 1 or more.
	ConfigFieldBurst = "burst"

	// ConfigFieldStore is the field holding the id of the store holding
	// the buckets, in the
	// [github.com/cjdias/flam-in-go/pkg/flam.IRateLimitStoreFactory], a
	// non-empty string.
	ConfigFieldStore = "store"

	// ConfigFieldFailOpen is the field holding the bool telling whether
	// the requests are served when the store fails, rather than answered
	// with a 503 envelope of [ErrStore].
	ConfigFieldFailOpen = "fail_open"

	// ConfigFieldTrustedProxyHeader is the field holding the name of the
	// header whose last IP is the one of the client, such as
	// "X-Forwarded-For", a string, empty for none.
	ConfigFieldTrustedProxyHeader = "trusted_proxy_header"

	// ConfigFieldIPv6Prefix is the field holding the int length, from 0 to
	// 128, of the prefix of an IPv6 address telling a client.
	ConfigFieldIPv6Prefix = "ipv6_prefix"
)

// Context fields of the [*flam.Error] values returned by the creator.
const (
	// ErrorFieldID holds the id of the middleware.
	ErrorFieldID = "id"

	// ErrorFieldField holds the name of an invalid configuration field.
	ErrorFieldField = "field"

	// ErrorFieldStore holds the id of the store of the middleware.
	ErrorFieldStore = "store"
)

// Defaults of the fields of a middleware configuration.
const (
	defaultRate               = 10.0
	defaultBurst              = 20
	defaultStore              = "memory"
	defaultFailOpen           = false
	defaultTrustedProxyHeader = ""
	defaultIPv6Prefix         = 64
)
