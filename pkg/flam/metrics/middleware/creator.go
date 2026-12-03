package middleware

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
// creation of a middleware.
type creatorArgs struct {
	dig.In

	Config     flam.IConfig
	Clock      flam.IClock
	Registerer prometheus.Registerer `optional:"true"`
}

// newCreator returns the [flam.IRestMiddlewareCreator] of the metrics
// middlewares, reading the defaults of the missing fields from the
// configuration. It is the provider registered by the bundle returned from
// [NewBundle].
func newCreator(
	args creatorArgs,
) flam.IRestMiddlewareCreator {
	return &creator{
		config:     args.Config,
		clock:      args.Clock,
		registerer: args.Registerer,
	}
}

// creator is the [flam.IRestMiddlewareCreator] of the configurations with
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

// Create returns the middleware of the namespace, the buckets and the
// status labelling of the configuration, or of their defaults, after
// registering its metrics, or taking those registered already by a
// middleware of the same namespace, when of the same buckets. When one of
// its metrics cannot be registered, those it registered are unregistered.
func (c *creator) Create(
	bag flam.IBag,
) (flam.IRestMiddleware, error) {
	id := bag.String(factory.ConfigFieldId)

	namespace, ok := c.field(bag, ConfigFieldNamespace, DefaultNamespaceConfigPath, defaultNamespace).(string)
	if !ok {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldNamespace)
	}
	buckets, ok := promreg.Buckets(c.field(bag, ConfigFieldBuckets, DefaultBucketsConfigPath, defaultBuckets()))
	if !ok {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldBuckets)
	}
	codeClass, ok := c.field(bag, ConfigFieldCodeClass, DefaultCodeClassConfigPath, defaultCodeClass).(bool)
	if !ok {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldCodeClass)
	}
	if c.registerer == nil {
		return nil, newErrMissingRegisterer(creatorCreateMessage, id)
	}

	labels := []string{LabelService, LabelEndpoint, LabelPattern, LabelMethod, LabelCode}
	r := promreg.NewRegistration(c.registerer)
	requests := promreg.Register(r, prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace,
		Subsystem: Subsystem,
		Name:      MetricRequests,
		Help:      creatorRequestsHelp,
	}, labels))
	duration := promreg.RegisterHistogram(r, prometheus.HistogramOpts{
		Namespace: namespace,
		Subsystem: Subsystem,
		Name:      MetricDuration,
		Help:      creatorDurationHelp,
		Buckets:   buckets,
	}, labels)
	inFlight := promreg.Register(r, prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: namespace,
		Subsystem: Subsystem,
		Name:      MetricInFlight,
		Help:      creatorInFlightHelp,
	}, labels[:3]))
	if err := r.Done(); err != nil {
		return nil, newErrRegister(creatorCreateMessage, id, err)
	}

	return &middleware{
		id:        id,
		clock:     c.clock,
		codeClass: codeClass,
		requests:  requests,
		duration:  duration,
		inFlight:  inFlight,
	}, nil
}

// field returns the value of the field of the middleware configuration,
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
const creatorCreateMessage = "unable to create metrics rest middleware"

// Help texts of the metrics.
const (
	creatorRequestsHelp = "Number of REST requests served, by endpoint, method and status."
	creatorDurationHelp = "Time taken to serve the REST requests, in seconds, by endpoint, method and status."
	creatorInFlightHelp = "Number of REST requests being served, by endpoint."
)
