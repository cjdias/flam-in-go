package full

import (
	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/broker"
	"github.com/cjdias/flam-in-go/pkg/flam/broker/brokers"
	"github.com/cjdias/flam-in-go/pkg/flam/bundle"
	"github.com/cjdias/flam-in-go/pkg/flam/cache"
	cacheadaptors "github.com/cjdias/flam-in-go/pkg/flam/cache/adaptors"
	cachekeygenerators "github.com/cjdias/flam-in-go/pkg/flam/cache/key_generators"
	cacheserializers "github.com/cjdias/flam-in-go/pkg/flam/cache/serializers"
	"github.com/cjdias/flam-in-go/pkg/flam/client"
	clientbreakers "github.com/cjdias/flam-in-go/pkg/flam/client/breakers"
	clientclients "github.com/cjdias/flam-in-go/pkg/flam/client/clients"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/pkg/flam/database/configs"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects"
	"github.com/cjdias/flam-in-go/pkg/flam/grpc"
	grpcinterceptors "github.com/cjdias/flam-in-go/pkg/flam/grpc/interceptors"
	grpcloggers "github.com/cjdias/flam-in-go/pkg/flam/grpc/loggers"
	grpcservers "github.com/cjdias/flam-in-go/pkg/flam/grpc/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/health"
	healthchecks "github.com/cjdias/flam-in-go/pkg/flam/health/checks"
	healthendpoints "github.com/cjdias/flam-in-go/pkg/flam/health/endpoints"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs"
	jobsqueues "github.com/cjdias/flam-in-go/pkg/flam/jobs/queues"
	"github.com/cjdias/flam-in-go/pkg/flam/lock"
	"github.com/cjdias/flam-in-go/pkg/flam/lock/lockers"
	"github.com/cjdias/flam-in-go/pkg/flam/log/slogbridge"
	"github.com/cjdias/flam-in-go/pkg/flam/metrics"
	metricsdatabase "github.com/cjdias/flam-in-go/pkg/flam/metrics/collectors/database"
	metricsredis "github.com/cjdias/flam-in-go/pkg/flam/metrics/collectors/redis"
	metricsendpoints "github.com/cjdias/flam-in-go/pkg/flam/metrics/endpoints"
	metricsmiddleware "github.com/cjdias/flam-in-go/pkg/flam/metrics/middleware"
	"github.com/cjdias/flam-in-go/pkg/flam/migration"
	migrationloggers "github.com/cjdias/flam-in-go/pkg/flam/migration/loggers"
	"github.com/cjdias/flam-in-go/pkg/flam/mongo"
	mongoconnections "github.com/cjdias/flam-in-go/pkg/flam/mongo/connections"
	"github.com/cjdias/flam-in-go/pkg/flam/outbox"
	outboxrelays "github.com/cjdias/flam-in-go/pkg/flam/outbox/relays"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
	ratelimitstores "github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores"
	"github.com/cjdias/flam-in-go/pkg/flam/redis"
	redisconnections "github.com/cjdias/flam-in-go/pkg/flam/redis/connections"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/logcontext"
	restloggers "github.com/cjdias/flam-in-go/pkg/flam/rest/loggers"
	restmiddlewares "github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/openapi"
	restservers "github.com/cjdias/flam-in-go/pkg/flam/rest/servers"
	"github.com/cjdias/flam-in-go/pkg/flam/scheduler"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets"
	secretssource "github.com/cjdias/flam-in-go/pkg/flam/secrets/source"
	secretsstores "github.com/cjdias/flam-in-go/pkg/flam/secrets/stores"
	"github.com/cjdias/flam-in-go/pkg/flam/tracing"
	tracingdatabase "github.com/cjdias/flam-in-go/pkg/flam/tracing/database"
	tracingexporters "github.com/cjdias/flam-in-go/pkg/flam/tracing/exporters"
	tracingmiddleware "github.com/cjdias/flam-in-go/pkg/flam/tracing/middleware"
	tracingredis "github.com/cjdias/flam-in-go/pkg/flam/tracing/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/translator"
	"github.com/cjdias/flam-in-go/pkg/flam/translator/translators"
	"github.com/cjdias/flam-in-go/pkg/flam/validator"
	validatorconverters "github.com/cjdias/flam-in-go/pkg/flam/validator/converters"
	validatorparsers "github.com/cjdias/flam-in-go/pkg/flam/validator/parsers"
	validatorvalidators "github.com/cjdias/flam-in-go/pkg/flam/validator/validators"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
	watchdogloggers "github.com/cjdias/flam-in-go/pkg/flam/watchdog/loggers"
)

// NewBundle returns the [flam.IBundle] registering the bundles of the
// features [github.com/cjdias/flam-in-go/pkg/flam/app.New] leaves out, each
// followed by the bundles of its drivers, in this order:
//   - [github.com/cjdias/flam-in-go/pkg/flam/database],
//     [github.com/cjdias/flam-in-go/pkg/flam/database/configs] and
//     [github.com/cjdias/flam-in-go/pkg/flam/database/dialects], providing the
//     [flam.IDatabaseConnectionFactory], its config and dialect factories, and
//     their drivers;
//   - [github.com/cjdias/flam-in-go/pkg/flam/migration] and
//     [github.com/cjdias/flam-in-go/pkg/flam/migration/loggers], providing the
//     [flam.IMigratorFactory], its logger factory, and its drivers;
//   - [github.com/cjdias/flam-in-go/pkg/flam/mongo] and
//     [github.com/cjdias/flam-in-go/pkg/flam/mongo/connections], providing the
//     [flam.IMongoConnectionFactory] and its drivers;
//   - [github.com/cjdias/flam-in-go/pkg/flam/redis] and
//     [github.com/cjdias/flam-in-go/pkg/flam/redis/connections], providing the
//     [flam.IRedisConnectionFactory] and its drivers;
//   - [github.com/cjdias/flam-in-go/pkg/flam/lock] and
//     [github.com/cjdias/flam-in-go/pkg/flam/lock/lockers], providing the
//     [flam.ILockerFactory] and its drivers;
//   - [github.com/cjdias/flam-in-go/pkg/flam/ratelimit] and
//     [github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores], providing the
//     [flam.IRateLimitStoreFactory] and its memory, redis and database
//     drivers;
//   - [github.com/cjdias/flam-in-go/pkg/flam/cache],
//     [github.com/cjdias/flam-in-go/pkg/flam/cache/serializers],
//     [github.com/cjdias/flam-in-go/pkg/flam/cache/key_generators] and
//     [github.com/cjdias/flam-in-go/pkg/flam/cache/adaptors], providing the
//     [flam.ICacheAdaptorFactory], its serializer and key generator factories,
//     and their drivers;
//   - [github.com/cjdias/flam-in-go/pkg/flam/translator] and
//     [github.com/cjdias/flam-in-go/pkg/flam/translator/translators],
//     providing the [flam.ITranslatorFactory] and its drivers;
//   - [github.com/cjdias/flam-in-go/pkg/flam/validator],
//     [github.com/cjdias/flam-in-go/pkg/flam/validator/parsers],
//     [github.com/cjdias/flam-in-go/pkg/flam/validator/validators] and
//     [github.com/cjdias/flam-in-go/pkg/flam/validator/converters], providing
//     the [flam.IValidatorFactory], its parser, validator and error converter
//     factories, and their drivers;
//   - [github.com/cjdias/flam-in-go/pkg/flam/secrets],
//     [github.com/cjdias/flam-in-go/pkg/flam/secrets/stores] and
//     [github.com/cjdias/flam-in-go/pkg/flam/secrets/source], providing the
//     [flam.ISecretStoreFactory], its drivers, and the configuration source
//     driver reading the secrets;
//   - [github.com/cjdias/flam-in-go/pkg/flam/client],
//     [github.com/cjdias/flam-in-go/pkg/flam/client/breakers] and
//     [github.com/cjdias/flam-in-go/pkg/flam/client/clients], providing the
//     [flam.IClientFactory], its circuit breaker factory, and their drivers;
//   - [github.com/cjdias/flam-in-go/pkg/flam/broker] and
//     [github.com/cjdias/flam-in-go/pkg/flam/broker/brokers], providing the
//     [flam.IBrokerFactory] and its drivers;
//   - [github.com/cjdias/flam-in-go/pkg/flam/jobs] and
//     [github.com/cjdias/flam-in-go/pkg/flam/jobs/queues], providing the
//     [flam.IJobQueueFactory], the workers of its queues, and its database
//     and broker drivers;
//   - [github.com/cjdias/flam-in-go/pkg/flam/outbox] and
//     [github.com/cjdias/flam-in-go/pkg/flam/outbox/relays], providing the
//     [flam.IOutboxRelayFactory] of the transactional outbox, the processes
//     of its relays, run by the kennel, and its database driver;
//   - [github.com/cjdias/flam-in-go/pkg/flam/scheduler], providing the
//     scheduler process, run by the kennel;
//   - [github.com/cjdias/flam-in-go/pkg/flam/log/slogbridge], providing the
//     [log/slog.Logger] over the [flam.ILogger];
//   - [github.com/cjdias/flam-in-go/pkg/flam/tracing],
//     [github.com/cjdias/flam-in-go/pkg/flam/tracing/exporters],
//     [github.com/cjdias/flam-in-go/pkg/flam/tracing/database] and
//     [github.com/cjdias/flam-in-go/pkg/flam/tracing/redis], providing the
//     OpenTelemetry tracer provider and propagator, the
//     [flam.ITracingExporterFactory] and its drivers, and the tracing of the
//     database and redis connections;
//   - [github.com/cjdias/flam-in-go/pkg/flam/metrics],
//     [github.com/cjdias/flam-in-go/pkg/flam/metrics/collectors/database] and
//     [github.com/cjdias/flam-in-go/pkg/flam/metrics/collectors/redis],
//     providing the Prometheus registry and the collectors of the database and
//     redis connection pools;
//   - [github.com/cjdias/flam-in-go/pkg/flam/rest],
//     [github.com/cjdias/flam-in-go/pkg/flam/rest/servers],
//     [github.com/cjdias/flam-in-go/pkg/flam/rest/loggers],
//     [github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares],
//     [github.com/cjdias/flam-in-go/pkg/flam/rest/logcontext] and
//     [github.com/cjdias/flam-in-go/pkg/flam/rest/openapi], providing the
//     [flam.IRestServerFactory], its logger adaptor and middleware factories,
//     their drivers, the log context extractor of the requests, and the
//     OpenAPI endpoints;
//   - [github.com/cjdias/flam-in-go/pkg/flam/tracing/middleware],
//     [github.com/cjdias/flam-in-go/pkg/flam/metrics/middleware] and
//     [github.com/cjdias/flam-in-go/pkg/flam/metrics/endpoints], providing the
//     tracing and metrics REST middlewares, and the metrics endpoint, once the
//     REST feature is registered;
//   - [github.com/cjdias/flam-in-go/pkg/flam/grpc],
//     [github.com/cjdias/flam-in-go/pkg/flam/grpc/servers],
//     [github.com/cjdias/flam-in-go/pkg/flam/grpc/loggers] and
//     [github.com/cjdias/flam-in-go/pkg/flam/grpc/interceptors], providing the
//     [flam.IGrpcServerFactory], its logger adaptor and interceptor factories,
//     and their drivers;
//   - [github.com/cjdias/flam-in-go/pkg/flam/health],
//     [github.com/cjdias/flam-in-go/pkg/flam/health/checks] and
//     [github.com/cjdias/flam-in-go/pkg/flam/health/endpoints], providing the
//     [flam.IHealthRegistry], its check drivers, and the health endpoints;
//   - [github.com/cjdias/flam-in-go/pkg/flam/watchdog] and
//     [github.com/cjdias/flam-in-go/pkg/flam/watchdog/loggers], providing the
//     [flam.IKennel], its logger adaptor factory, and its drivers, last, as
//     running the kennel blocks while its processes run.
//
// Do not register any of these bundles along with this one, as a bundle
// id can only be registered once.
func NewBundle() flam.IBundle {
	return &bundleImpl{}
}

// bundleImpl is the [flam.IBundle] returned by [NewBundle].
type bundleImpl struct{}

// compile time check that *bundleImpl implements IBundle
var _ flam.IBundle = (*bundleImpl)(nil)

func (b *bundleImpl) Id() string {
	return bundleId
}

func (b *bundleImpl) Register(
	app flam.IApp,
) error {
	return bundle.NewRegisterer(app).
		QueueBundle(database.NewBundle()).
		QueueBundle(configs.NewBundle()).
		QueueBundle(dialects.NewBundle()).
		QueueBundle(migration.NewBundle()).
		QueueBundle(migrationloggers.NewBundle()).
		QueueBundle(mongo.NewBundle()).
		QueueBundle(mongoconnections.NewBundle()).
		QueueBundle(redis.NewBundle()).
		QueueBundle(redisconnections.NewBundle()).
		QueueBundle(lock.NewBundle()).
		QueueBundle(lockers.NewBundle()).
		QueueBundle(ratelimit.NewBundle()).
		QueueBundle(ratelimitstores.NewBundle()).
		QueueBundle(cache.NewBundle()).
		QueueBundle(cacheserializers.NewBundle()).
		QueueBundle(cachekeygenerators.NewBundle()).
		QueueBundle(cacheadaptors.NewBundle()).
		QueueBundle(translator.NewBundle()).
		QueueBundle(translators.NewBundle()).
		QueueBundle(validator.NewBundle()).
		QueueBundle(validatorparsers.NewBundle()).
		QueueBundle(validatorvalidators.NewBundle()).
		QueueBundle(validatorconverters.NewBundle()).
		QueueBundle(secrets.NewBundle()).
		QueueBundle(secretsstores.NewBundle()).
		QueueBundle(secretssource.NewBundle()).
		QueueBundle(client.NewBundle()).
		QueueBundle(clientbreakers.NewBundle()).
		QueueBundle(clientclients.NewBundle()).
		QueueBundle(broker.NewBundle()).
		QueueBundle(brokers.NewBundle()).
		QueueBundle(jobs.NewBundle()).
		QueueBundle(jobsqueues.NewBundle()).
		QueueBundle(outbox.NewBundle()).
		QueueBundle(outboxrelays.NewBundle()).
		QueueBundle(scheduler.NewBundle()).
		QueueBundle(slogbridge.NewBundle()).
		QueueBundle(tracing.NewBundle()).
		QueueBundle(tracingexporters.NewBundle()).
		QueueBundle(tracingdatabase.NewBundle()).
		QueueBundle(tracingredis.NewBundle()).
		QueueBundle(metrics.NewBundle()).
		QueueBundle(metricsdatabase.NewBundle()).
		QueueBundle(metricsredis.NewBundle()).
		QueueBundle(rest.NewBundle()).
		QueueBundle(restservers.NewBundle()).
		QueueBundle(restloggers.NewBundle()).
		QueueBundle(restmiddlewares.NewBundle()).
		QueueBundle(logcontext.NewBundle()).
		QueueBundle(openapi.NewBundle()).
		QueueBundle(tracingmiddleware.NewBundle()).
		QueueBundle(metricsmiddleware.NewBundle()).
		QueueBundle(metricsendpoints.NewBundle()).
		QueueBundle(grpc.NewBundle()).
		QueueBundle(grpcservers.NewBundle()).
		QueueBundle(grpcloggers.NewBundle()).
		QueueBundle(grpcinterceptors.NewBundle()).
		QueueBundle(health.NewBundle()).
		QueueBundle(healthchecks.NewBundle()).
		QueueBundle(healthendpoints.NewBundle()).
		QueueBundle(watchdog.NewBundle()).
		QueueBundle(watchdogloggers.NewBundle()).
		Register()
}
