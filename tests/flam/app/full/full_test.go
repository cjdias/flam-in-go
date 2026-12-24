package full

import (
	"context"
	"testing"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/app/full"
	"github.com/cjdias/flam-in-go/pkg/flam/cache"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/migration"
	"github.com/cjdias/flam-in-go/pkg/flam/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections/mini"
	"github.com/cjdias/flam-in-go/pkg/flam/translator"
	parserstandard "github.com/cjdias/flam-in-go/pkg/flam/validator/parsers/standard"
	validatorstandard "github.com/cjdias/flam-in-go/pkg/flam/validator/validators/standard"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// bundleIds are the ids of the bundles registered by full.NewBundle, in
// registration order.
var bundleIds = []string{
	"flam.database", "flam.database.configs", "flam.database.configs.standard", "flam.database.dialects", "flam.database.dialects.sqlite", "flam.database.dialects.mysql", "flam.database.dialects.postgres",
	"flam.migration", "flam.migration.loggers", "flam.migration.loggers.standard",
	"flam.mongo", "flam.mongo.connections", "flam.mongo.connections.standard",
	"flam.redis", "flam.redis.connections", "flam.redis.connections.standard", "flam.redis.connections.mini",
	"flam.lock", "flam.lock.lockers", "flam.lock.lockers.redis", "flam.lock.lockers.memory",
	"flam.ratelimit", "flam.ratelimit.stores", "flam.ratelimit.stores.memory", "flam.ratelimit.stores.redis", "flam.ratelimit.stores.database",
	"flam.cache", "flam.cache.serializers", "flam.cache.serializers.json", "flam.cache.key_generators", "flam.cache.key_generators.field", "flam.cache.adaptors", "flam.cache.adaptors.redis", "flam.cache.adaptors.memory", "flam.cache.adaptors.invalidating",
	"flam.translator", "flam.translator.translators", "flam.translator.translators.english", "flam.translator.translators.portuguese", "flam.translator.translators.spanish", "flam.translator.translators.french", "flam.translator.translators.german",
	"flam.validator", "flam.validator.parsers", "flam.validator.parsers.standard", "flam.validator.validators", "flam.validator.validators.standard", "flam.validator.converters", "flam.validator.converters.envelope",
	"flam.secrets", "flam.secrets.stores", "flam.secrets.stores.env", "flam.secrets.stores.file", "flam.secrets.stores.vault", "flam.secrets.stores.awssm", "flam.secrets.stores.gcpsm", "flam.secrets.source",
	"flam.client", "flam.client.breakers", "flam.client.breakers.standard", "flam.client.clients", "flam.client.clients.standard",
	"flam.broker", "flam.broker.brokers", "flam.broker.brokers.redis", "flam.broker.brokers.nats", "flam.broker.brokers.kafka",
	"flam.jobs", "flam.jobs.queues", "flam.jobs.queues.database", "flam.jobs.queues.broker",
	"flam.outbox", "flam.outbox.relays", "flam.outbox.relays.database",
	"flam.scheduler",
	"flam.log.slog",
	"flam.tracing", "flam.tracing.exporters", "flam.tracing.exporters.none", "flam.tracing.exporters.otlphttp", "flam.tracing.database", "flam.tracing.redis",
	"flam.metrics", "flam.metrics.collectors.database", "flam.metrics.collectors.redis",
	"flam.rest", "flam.rest.servers", "flam.rest.servers.standard", "flam.rest.loggers", "flam.rest.loggers.standard", "flam.rest.middlewares", "flam.rest.middlewares.envelope", "flam.rest.middlewares.log", "flam.rest.middlewares.jwt", "flam.rest.middlewares.apikey", "flam.rest.middlewares.authz", "flam.rest.middlewares.ratelimit", "flam.rest.middlewares.requestid", "flam.rest.middlewares.cors", "flam.rest.middlewares.bodylimit", "flam.rest.middlewares.timeout", "flam.rest.middlewares.secure", "flam.rest.middlewares.compress", "flam.rest.middlewares.etag", "flam.rest.middlewares.idempotency", "flam.rest.logcontext", "flam.rest.openapi", "flam.rest.middlewares.tracing",
	"flam.metrics.middleware", "flam.metrics.endpoints",
	"flam.grpc", "flam.grpc.servers", "flam.grpc.servers.standard", "flam.grpc.loggers", "flam.grpc.loggers.standard", "flam.grpc.interceptors", "flam.grpc.interceptors.recovery", "flam.grpc.interceptors.log", "flam.grpc.interceptors.tracing", "flam.grpc.interceptors.metrics",
	"flam.health", "flam.health.checks", "flam.health.checks.database", "flam.health.checks.redis", "flam.health.checks.kennel", "flam.health.checks.broker", "flam.health.checks.http", "flam.health.checks.disk", "flam.health.endpoints",
	"flam.watchdog", "flam.watchdog.loggers", "flam.watchdog.loggers.standard",
}

// job is a watchdog process ending at once.
type job struct{}

func (job) Id() string                { return "job" }
func (job) Run(context.Context) error { return nil }
func (job) IsRunning() bool           { return false }
func (job) Close() error              { return nil }

// item is the object cached and validated by the tests.
type item struct {
	Id   int
	Name string `validate:"required"`
}

func Test_Bundle(t *testing.T) {
	t.Run("should register every opt-in feature bundle", func(t *testing.T) {
		b := full.NewBundle()
		testutil.Equal(t, "Id()", b.Id(), "flam.full")

		a := testutil.NewApp()
		testutil.NoError(t, a.RegisterBundle(b))
		var registered []string
		for _, call := range a.Calls() {
			if len(call) > len("bundle:") && call[:len("bundle:")] == "bundle:" {
				registered = append(registered, call[len("bundle:"):])
			}
		}
		testutil.Equal(t, "bundles", registered, append([]string{"flam.full"}, bundleIds...))
	})

	t.Run("should be refused by an application registering its bundles already", func(t *testing.T) {
		a := app.New(nil)
		testutil.NoError(t, a.RegisterBundle(database.NewBundle()))
		if err := a.RegisterBundle(full.NewBundle()); err == nil {
			t.Fatal("RegisterBundle() did not fail")
		}
	})
}

func Test_New(t *testing.T) {
	t.Run("should register the core and opt-in bundles", func(t *testing.T) {
		a := full.New(nil)
		for _, id := range append([]string{"flam.config", "flam.log", "flam.full"}, bundleIds...) {
			testutil.Equal(t, "HasBundle("+id+")", a.HasBundle(id), true)
		}
		testutil.NoError(t, a.Run())
		testutil.NoError(t, a.Close())
	})

	t.Run("should use every feature", func(t *testing.T) {
		values := container.Bag{}
		for _, v := range []struct {
			path  string
			value any
		}{
			{database.DialectConfigPath + ".main", container.Bag{factory.ConfigFieldDriver: sqlite.Driver, sqlite.ConfigFieldPath: ":memory:"}},
			{database.ConnectionConfigPath + ".main", container.Bag{database.ConfigFieldDialect: "main"}},
			{migration.MigratorConfigPath + ".main", container.Bag{migration.ConfigFieldConnection: "main"}},
			{redis.ConnectionConfigPath + ".main", container.Bag{factory.ConfigFieldDriver: mini.Driver}},
			{cache.AdaptorConfigPath + ".main", container.Bag{factory.ConfigFieldDriver: "flam.cache.adaptors.driver.redis", "connection": "main"}},
			{translator.ConfigPath + ".en.translations", container.Bag{"welcome": "Welcome, {0}!"}},
			{parserstandard.DefaultTranslatorConfigPath, "en"},
		} {
			testutil.NoError(t, values.Set(v.path, v.value))
		}
		a := full.New(values)
		testutil.NoError(t, a.Boot())
		defer func() { testutil.NoError(t, a.Close()) }()

		t.Run("should list the migrations", func(t *testing.T) {
			testutil.NoError(t, a.Invoke(func(migrators flam.IMigratorFactory) error {
				m, err := migrators.Get("main")
				if err != nil {
					return err
				}
				_, err = m.List()
				return err
			}))
		})

		t.Run("should cache through the redis adaptor", func(t *testing.T) {
			testutil.NoError(t, a.Invoke(func(adaptors flam.ICacheAdaptorFactory) error {
				adaptor, err := adaptors.Get("main")
				if err != nil {
					return err
				}
				return adaptor.Set(context.Background(), &item{Id: 1})
			}))
		})

		t.Run("should translate", func(t *testing.T) {
			testutil.NoError(t, a.Invoke(func(translators flam.ITranslatorFactory) error {
				tr, err := translators.Get("en")
				if err != nil {
					return err
				}
				got, err := tr.T("welcome", "Ann")
				testutil.Equal(t, "T()", got, "Welcome, Ann!")
				return err
			}))
		})

		t.Run("should validate", func(t *testing.T) {
			testutil.NoError(t, a.Invoke(func(validators flam.IValidatorFactory) error {
				v, err := validators.Get(validatorstandard.Id)
				if err != nil {
					return err
				}
				testutil.Equal(t, "Validate()", v.Validate(&item{Id: 1}), any([]flam.ValidationError{
					{ParamName: "Name", ErrorId: 104, ErrorMessage: "Name is a required field"},
				}))
				return nil
			}))
		})

		t.Run("should add a job to the kennel", func(t *testing.T) {
			testutil.NoError(t, a.Invoke(func(kennel flam.IKennel) error {
				return kennel.Add("job", true, "standard", job{})
			}))
		})
	})
}
