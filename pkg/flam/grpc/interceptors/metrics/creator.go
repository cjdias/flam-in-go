package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/promreg"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/settings"
)

// creatorArgs are the dependencies of the creator, taken from the
// container. The registerer is optional, so that registering the driver
// does not require the metrics feature: its absence only fails the
// creation of an interceptor.
type creatorArgs struct {
	dig.In

	Config     flam.IConfig
	Clock      flam.IClock
	Registerer prometheus.Registerer `optional:"true"`
}

// newCreator returns the [flam.IGrpcInterceptorCreator] of the metrics
// interceptors, reading the defaults of the missing fields from the
// configuration. It is the provider registered by the bundle returned from
// [NewBundle].
func newCreator(
	args creatorArgs,
) flam.IGrpcInterceptorCreator {
	return &creator{
		config:     args.Config,
		clock:      args.Clock,
		registerer: args.Registerer,
	}
}

// creator is the [flam.IGrpcInterceptorCreator] of the configurations with
// the [Driver] driver.
type creator struct {
	config     flam.IConfig
	clock      flam.IClock
	registerer prometheus.Registerer
}

func (c *creator) Accept(
	bag flam.IBag,
) bool {
	return bag.String(factory.ConfigFieldDriver) == Driver
}

// Create returns the interceptor of the namespace and the buckets of the
// configuration, or of their defaults, after registering its metrics, or
// taking those registered already by an interceptor of the same
// namespace, when of the same buckets. When one of its metrics cannot be
// registered, those it registered are unregistered.
func (c *creator) Create(
	bag flam.IBag,
) (flam.IGrpcInterceptor, error) {
	id := bag.String(factory.ConfigFieldId)

	namespace, ok := c.field(bag, ConfigFieldNamespace, DefaultNamespaceConfigPath, defaultNamespace).(string)
	if !ok {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldNamespace)
	}
	buckets, ok := promreg.Buckets(c.field(bag, ConfigFieldBuckets, DefaultBucketsConfigPath, defaultBuckets()))
	if !ok {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldBuckets)
	}
	if c.registerer == nil {
		return nil, newErrMissingRegisterer(creatorCreateMessage, id)
	}

	labels := []string{LabelService, LabelMethod, LabelCode}
	r := promreg.NewRegistration(c.registerer)
	handled := promreg.Register(r, prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace,
		Subsystem: Subsystem,
		Name:      MetricHandled,
		Help:      creatorHandledHelp,
	}, labels))
	duration := promreg.RegisterHistogram(r, prometheus.HistogramOpts{
		Namespace: namespace,
		Subsystem: Subsystem,
		Name:      MetricDuration,
		Help:      creatorDurationHelp,
		Buckets:   buckets,
	}, labels)
	if err := r.Done(); err != nil {
		return nil, newErrRegister(creatorCreateMessage, id, err)
	}

	return &interceptor{
		id:       id,
		clock:    c.clock,
		handled:  handled,
		duration: duration,
	}, nil
}

// field returns the value of the field of the interceptor configuration,
// or else the one stored in the configuration at the default path, or
// else the built-in default, as the field is optional.
func (c *creator) field(
	bag flam.IBag,
	field string,
	defaultPath string,
	builtIn any,
) any {
	return settings.Field(c.config, bag, field, defaultPath, builtIn)
}

// creatorCreateMessage is the message of the errors returned by Create.
const creatorCreateMessage = "unable to create metrics grpc interceptor"

// Help texts of the metrics.
const (
	creatorHandledHelp  = "Number of gRPC calls served, by service, method and code."
	creatorDurationHelp = "Time taken to serve the gRPC calls, in seconds, by service, method and code."
)
