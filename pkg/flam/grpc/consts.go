package grpc

// bundleId is the id of the bundle returned by [NewBundle].
const bundleId = "flam.grpc"

// LogChannel is the log channel of the entries of the standard logger
// adaptor and of the log and recovery interceptors, unless their channel
// field is set: list it in the channels of the log streams to keep them.
const LogChannel = bundleId

// Configuration paths and container groups of the servers, the logger
// adaptors, the interceptors and the services.
const (
	// ServerConfigPath is the configuration path holding one server
	// configuration per server id, as read by the server factory.
	ServerConfigPath = bundleId + ".servers"

	// ServerDefaultsConfigPath is the configuration path holding the defaults
	// of the fields of the server drivers, one entry per driver, set by their
	// bundles.
	ServerDefaultsConfigPath = bundleId + ".defaults.servers"

	// ServerCreatorGroup is the container group the server driver bundles
	// provide their [flam.IGrpcServerCreator] in, collected by the server
	// factory.
	ServerCreatorGroup = bundleId + ".servers.creator"

	// LoggerConfigPath is the configuration path holding one logger
	// adaptor configuration per adaptor id, as read by the logger adaptor
	// factory.
	LoggerConfigPath = bundleId + ".loggers"

	// LoggerDefaultsConfigPath is the configuration path holding the defaults
	// of the fields of the logger drivers, one entry per driver, set by their
	// bundles.
	LoggerDefaultsConfigPath = bundleId + ".defaults.loggers"

	// LoggerCreatorGroup is the container group the logger adaptor driver
	// bundles provide their [flam.IGrpcLoggerAdaptorCreator] in, collected
	// by the logger adaptor factory.
	LoggerCreatorGroup = bundleId + ".loggers.creator"

	// InterceptorConfigPath is the configuration path holding one
	// interceptor configuration per interceptor id, as read by the
	// interceptor factory.
	InterceptorConfigPath = bundleId + ".interceptors"

	// InterceptorDefaultsConfigPath is the configuration path holding the
	// defaults of the fields of the interceptor drivers, one entry per driver,
	// set by their bundles.
	InterceptorDefaultsConfigPath = bundleId + ".defaults.interceptors"

	// InterceptorCreatorGroup is the container group the interceptor
	// driver bundles provide their [flam.IGrpcInterceptorCreator] in,
	// collected by the interceptor factory.
	InterceptorCreatorGroup = bundleId + ".interceptors.creator"

	// ServiceGroup is the container group the application provides its
	// [flam.IGrpcServiceRegister] values in, registering their services on
	// the servers of their group when created.
	ServiceGroup = bundleId + ".services"
)

// Configuration paths of the values taken by the fields missing from a
// server configuration, whatever its driver.
const (
	// DefaultLoggerConfigPath is the path of the default id of the logger
	// adaptor of the servers, set by the bundle of
	// [github.com/cjdias/flam-in-go/pkg/flam/grpc/loggers/standard] to its
	// adaptor, and unset otherwise: the servers then have no logger
	// adaptor.
	DefaultLoggerConfigPath = ServerDefaultsConfigPath + ".logger"

	// DefaultInterceptorsConfigPath is the path of the default list of the
	// ids of the interceptors of the servers, set by the bundle of
	// [github.com/cjdias/flam-in-go/pkg/flam/grpc/interceptors/recovery]
	// to its interceptor alone, so that a panic of a handler does not end
	// the process, and unset otherwise: the servers then have no
	// interceptor.
	DefaultInterceptorsConfigPath = ServerDefaultsConfigPath + ".interceptors"
)

// Context fields of the [*flam.Error] values returned by the package.
const (
	// ErrorFieldID holds the id of a server.
	ErrorFieldID = "id"
)
