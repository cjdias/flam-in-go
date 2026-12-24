package stores

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/config"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	flamdatabase "github.com/cjdias/flam-in-go/pkg/flam/database"
	dbstandard "github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/database"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/memory"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/redis"
	flamredis "github.com/cjdias/flam-in-go/pkg/flam/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/redis/connections/mini"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// now is the time of the clocks of the tests.
var now = time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC)

// drivers are the drivers the shared tests run with.
var drivers = []string{memory.Driver, redis.Driver, database.Driver}

// backends tells which backends an app is given.
type backends struct {
	redis    bool // the redis bundles and a mini connection "main"
	database bool // the database bundles and a SQLite connection "main"
}

// newApp returns a testutil.App with the config, ratelimit and store
// driver bundles, the bundles of the backends, the clock, unless nil, and
// the values.
func newApp(t *testing.T, values map[string]any, clock flam.IClock, with backends) *testutil.App {
	t.Helper()
	bundles := []flam.IBundle{config.NewBundle()}
	if with.redis {
		bundles = append(bundles, flamredis.NewBundle(), mini.NewBundle())
	}
	if with.database {
		bundles = append(bundles, flamdatabase.NewBundle(), dbstandard.NewBundle(), sqlite.NewBundle())
	}
	bundles = append(bundles, ratelimit.NewBundle(), stores.NewBundle())
	bag := container.Bag{}
	// the app of the tests configures the bundles it registers only, not
	// the ones they register
	for _, b := range append(bundles, memory.NewBundle()) {
		if configurable, ok := b.(flam.IConfigurableBundle); ok {
			testutil.NoError(t, configurable.Config(bag))
		}
	}
	for path, value := range map[string]any{
		flamredis.ConnectionConfigPath + ".main": container.Bag{
			factory.ConfigFieldDriver:       mini.Driver,
			flamredis.ConfigFieldMaxRetries: -1,
		},
		flamdatabase.DialectConfigPath + ".main": container.Bag{
			factory.ConfigFieldDriver: sqlite.Driver,
			sqlite.ConfigFieldPath:    filepath.Join(t.TempDir(), "app.db"),
			sqlite.ConfigFieldParams:  container.Bag{"_busy_timeout": 10000, "_journal_mode": "WAL"},
		},
		flamdatabase.ConnectionConfigPath + ".main": container.Bag{flamdatabase.ConfigFieldDialect: "main"},
	} {
		testutil.NoError(t, bag.Set(path, value))
	}
	for path, value := range values {
		testutil.NoError(t, bag.Set(path, value))
	}
	app := testutil.NewApp()
	if clock != nil {
		testutil.NoError(t, app.Provide(func() flam.IClock { return clock }))
	}
	for _, b := range bundles {
		testutil.NoError(t, app.RegisterBundle(b))
	}
	testutil.NoError(t, app.Invoke(func(c flam.IConfig) error { return c.AddDefaults(bag) }))
	t.Cleanup(func() {
		_ = ratelimit.NewBundle().(flam.IClosableBundle).Close(app)
		if with.redis {
			_ = flamredis.NewBundle().(flam.IClosableBundle).Close(app)
		}
		if with.database {
			_ = app.Invoke(func(f flam.IDatabaseConnectionFactory) error { return f.Close() })
		}
	})
	return app
}

// newStore returns the store "main" of the fields, created by the factory
// of an app with the clock, unless nil, the backends and the values.
func newStore(
	t *testing.T, fields container.Bag, values map[string]any, clock flam.IClock, with backends,
) (flam.IRateLimitStore, error) {
	t.Helper()
	all := map[string]any{ratelimit.StoreConfigPath + ".main": fields}
	for path, value := range values {
		all[path] = value
	}
	app := newApp(t, all, clock, with)
	var s flam.IRateLimitStore
	var err error
	testutil.NoError(t, app.Invoke(func(f flam.IRateLimitStoreFactory) { s, err = f.Get("main") }))
	return s, err
}

// harness holds two stores of a driver sharing their buckets, the fake
// clock they read, and the backend of their driver.
type harness struct {
	clock  *testutil.Clock
	server *miniredis.Miniredis     // the redis driver only
	redis  flam.IRedisConnection    // the redis driver only
	conn   flam.IDatabaseConnection // the database driver only
	first  flam.IRateLimitStore
	second flam.IRateLimitStore // the first one for the memory driver
}

// newHarness returns the harness of the driver, the fields overriding
// the ones of its stores.
func newHarness(t *testing.T, driver string, fields container.Bag) *harness {
	t.Helper()
	all := container.Bag{factory.ConfigFieldDriver: driver}
	switch driver {
	case redis.Driver:
		all[redis.ConfigFieldConnection] = "main"
		all[redis.ConfigFieldPrefix] = "test:"
	case database.Driver:
		all[database.ConfigFieldConnection] = "main"
	}
	for field, value := range fields {
		all[field] = value
	}
	h := &harness{clock: testutil.NewClock(now)}
	app := newApp(t, map[string]any{
		ratelimit.StoreConfigPath + ".first":  all,
		ratelimit.StoreConfigPath + ".second": all,
	}, h.clock, backends{redis: driver == redis.Driver, database: driver == database.Driver})
	testutil.NoError(t, app.Invoke(func(f flam.IRateLimitStoreFactory) error {
		var err error
		h.first, err = f.Get("first")
		h.second = h.first
		if err != nil || driver == memory.Driver {
			return err
		}
		h.second, err = f.Get("second")
		return err
	}))
	switch driver {
	case redis.Driver:
		testutil.NoError(t, app.Invoke(func(cf flam.IRedisConnectionFactory) error {
			var err error
			h.redis, err = cf.Get("main")
			h.server, _ = mini.Server(h.redis)
			return err
		}))
	case database.Driver:
		testutil.NoError(t, app.Invoke(func(cf flam.IDatabaseConnectionFactory) (err error) {
			h.conn, err = cf.Get("main")
			return err
		}))
	}
	return h
}

// take is a take expected from a store, and its outcome.
type take struct {
	key     string
	allowed bool
	wait    time.Duration
}

// assertTakes asserts the outcome of the takes from the store, in order,
// under the limit.
func assertTakes(t *testing.T, s flam.IRateLimitStore, limit flam.RateLimit, takes ...take) {
	t.Helper()
	for i, tc := range takes {
		allowed, wait, err := s.Take(t.Context(), tc.key, limit)
		testutil.NoError(t, err)
		if allowed != tc.allowed || wait != tc.wait {
			t.Fatalf("take %d of %q = (%v, %v), want (%v, %v)", i, tc.key, allowed, wait, tc.allowed, tc.wait)
		}
	}
}

// allowed returns the take of the key finding a token.
func allowed(key string) take {
	return take{key: key, allowed: true}
}

// limited returns the take of the key finding no token for the wait.
func limited(key string, wait time.Duration) take {
	return take{key: key, wait: wait}
}
