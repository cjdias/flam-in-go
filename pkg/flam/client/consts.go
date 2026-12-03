package client

// bundleId is the id of the bundle returned by [NewBundle].
const bundleId = "flam.client"

// Configuration paths and container groups of the clients and the circuit
// breakers.
const (
	// ClientConfigPath is the configuration path holding one client
	// configuration per client id, as read by the client factory.
	ClientConfigPath = bundleId + ".clients"

	// ClientDefaultsConfigPath is the configuration path holding the defaults
	// of the fields of the client drivers, one entry per driver, set by their
	// bundles.
	ClientDefaultsConfigPath = bundleId + ".defaults.clients"

	// ClientCreatorGroup is the container group the client driver bundles
	// provide their [flam.IClientCreator] in, collected by the client
	// factory.
	ClientCreatorGroup = bundleId + ".clients.creator"

	// BreakerConfigPath is the configuration path holding one circuit
	// breaker configuration per breaker id, as read by the circuit breaker
	// factory.
	BreakerConfigPath = bundleId + ".breakers"

	// BreakerDefaultsConfigPath is the configuration path holding the defaults
	// of the fields of the breaker drivers, one entry per driver, set by their
	// bundles.
	BreakerDefaultsConfigPath = bundleId + ".defaults.breakers"

	// BreakerCreatorGroup is the container group the circuit breaker
	// driver bundles provide their [flam.IClientCircuitBreakerCreator] in,
	// collected by the circuit breaker factory.
	BreakerCreatorGroup = bundleId + ".breakers.creator"
)

// Configuration paths of the values taken by the fields missing from a
// client configuration, whatever its driver.
const (
	// DefaultBreakerConfigPath is the path of the default id of the
	// circuit breaker of the clients, unset unless set by the application:
	// the clients then have no circuit breaker.
	DefaultBreakerConfigPath = ClientDefaultsConfigPath + ".breaker"
)
