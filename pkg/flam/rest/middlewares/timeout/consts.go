package timeout

import (
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
)

// bundleId is the id of the bundle returned by [NewBundle].
const bundleId = "flam.rest.middlewares.timeout"

// Configuration paths of the values taken by the fields missing from a
// middleware configuration.
const (
	// DefaultTimeoutConfigPath is the path of the default of
	// [ConfigFieldTimeout], "30s" unless changed.
	DefaultTimeoutConfigPath = rest.MiddlewareDefaultsConfigPath + ".timeout.timeout"

	// DefaultChannelConfigPath is the path of the default of
	// [ConfigFieldChannel], "flam.rest" unless changed.
	DefaultChannelConfigPath = rest.MiddlewareDefaultsConfigPath + ".timeout.channel"

	// DefaultLevelConfigPath is the path of the default of
	// [ConfigFieldLevel], "error" unless changed.
	DefaultLevelConfigPath = rest.MiddlewareDefaultsConfigPath + ".timeout.level"
)

const (
	// Id is the id of the middleware configured by the bundle returned
	// from [NewBundle].
	Id = "timeout"

	// Driver is the driver name of the timeout middlewares, held by the
	// [github.com/cjdias/flam-in-go/pkg/flam/factory.ConfigFieldDriver]
	// field of their configuration.
	Driver = "flam.rest.middlewares.driver.timeout"
)

// Fields of a timeout middleware configuration.
const (
	// ConfigFieldTimeout is the field holding the time a handler may take
	// to serve a request, a [time.Duration] or a string such as "30s", of
	// more than 0.
	ConfigFieldTimeout = "timeout"

	// ConfigFieldChannel is the field holding the log channel of the
	// entries reporting the panics of the handlers raised once their
	// request was answered.
	ConfigFieldChannel = "channel"

	// ConfigFieldLevel is the field holding the level of the entries, a
	// whole number, a [flam.LogLevel] included, or a level name such as
	// "error", as [flam.LogLevel] From reads it.
	ConfigFieldLevel = "level"
)

// Context fields of the log entries.
const (
	// ContextFieldEndpoint holds the id of the endpoint.
	ContextFieldEndpoint = "endpoint"

	// ContextFieldPattern holds the pattern of the endpoint.
	ContextFieldPattern = "pattern"

	// ContextFieldPanic holds the value the handler panicked with.
	ContextFieldPanic = "panic"

	// ContextFieldStack holds the stack of the handler when it panicked.
	ContextFieldStack = "stack"
)

// Context fields of the [*flam.Error] values returned by the creator.
const (
	// ErrorFieldID holds the id of the middleware.
	ErrorFieldID = "id"

	// ErrorFieldField holds the name of an invalid configuration field.
	ErrorFieldField = "field"
)

// Defaults of the fields of a middleware configuration.
const (
	defaultTimeout = 30 * time.Second
	defaultChannel = "flam.rest"
	defaultLevel   = flam.LogError
)
