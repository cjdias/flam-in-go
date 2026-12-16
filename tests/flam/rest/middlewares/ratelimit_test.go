package middlewares

import (
	"context"
	"errors"
	"math"
	"net/http"
	"sync"
	"testing"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/config"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	flamratelimit "github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/memory"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
	"github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/ratelimit"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// principalSetter is a middleware setting the principal of the requests
// to the value of their X-Principal header, when they hold one.
type principalSetter struct{}

func (principalSetter) Id() string { return "principal" }

func (principalSetter) Wrap(_ flam.RestEndpoint, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if principal := req.Header.Get("X-Principal"); principal != "" {
			req = req.WithContext(rest.WithPrincipal(req.Context(), principal))
		}
		next.ServeHTTP(w, req)
	})
}

// failingStores is a bundle configuring the rate limit store "failing",
// whose takes fail.
type failingStores struct{}

func (failingStores) Id() string { return "test.ratelimit.stores.failing" }

func (failingStores) Config(bag flam.IBag) error {
	return bag.Set(flamratelimit.StoreConfigPath+".failing", container.Bag{factory.ConfigFieldDriver: "failing"})
}

func (failingStores) Register(app flam.IApp) error {
	return app.Provide(func() flam.IRateLimitStoreCreator { return failingStoreCreator{} }, dig.Group(flamratelimit.StoreCreatorGroup))
}

// failingStoreCreator creates the stores of the "failing" driver.
type failingStoreCreator struct{}

func (failingStoreCreator) Accept(bag flam.IBag) bool {
	return bag.String(factory.ConfigFieldDriver) == "failing"
}

func (failingStoreCreator) Create(bag flam.IBag) (flam.IRateLimitStore, error) {
	return failingStore{id: bag.String(factory.ConfigFieldId)}, nil
}

// failingStore is a rate limit store whose takes fail.
type failingStore struct{ id string }

func (s failingStore) Id() string { return s.id }

func (failingStore) Take(context.Context, string, flam.RateLimit) (bool, time.Duration, error) {
	return false, 0, errors.New("down")
}

// ratelimitStores are the bundles of the rate limit stores of the
// middlewares of the tests: the memory one and the failing one.
func ratelimitStores() []flam.IBundle {
	return []flam.IBundle{flamratelimit.NewBundle(), memory.NewBundle(), failingStores{}}
}

// createRatelimit returns the ratelimit middleware "main" of the fields,
// created with the ratelimit bundle, the store bundles, the values and the
// clock.
func createRatelimit(t *testing.T, fields container.Bag, values map[string]any, clock flam.IClock) (flam.IRestMiddleware, error) {
	t.Helper()
	return create(t, ratelimit.NewBundle(), ratelimit.Driver, fields, values, deps{clock: clock, bundles: ratelimitStores()})
}

// ratelimitFrom returns a request of the remote address, with the headers
// given as name and value pairs.
func ratelimitFrom(remote string, headers ...string) *http.Request {
	req := authRequest("/items/1", headers...)
	req.RemoteAddr = remote
	return req
}

// assertAllowed asserts that the requests are served, in order, through
// the middlewares.
func assertAllowed(t *testing.T, name string, mws []flam.IRestMiddleware, reqs ...*http.Request) {
	t.Helper()
	for _, req := range reqs {
		result := authServe(t, req, mws...)
		testutil.Equal(t, name+" status", result.rec.Code, http.StatusNoContent)
		testutil.Equal(t, name+" served", result.served, true)
	}
}

// assertLimited asserts that the request is answered with a 429 of the
// Retry-After seconds through the middlewares.
func assertLimited(t *testing.T, mws []flam.IRestMiddleware, req *http.Request, retryAfter string) {
	t.Helper()
	assertProblem(t, authServe(t, req, mws...), http.StatusTooManyRequests, "rate limit exceeded", "Retry-After", retryAfter)
}

func Test_Ratelimit_Bundle(t *testing.T) {
	t.Run("should configure the ratelimit middleware", func(t *testing.T) {
		b := ratelimit.NewBundle()
		testutil.Equal(t, "Id()", b.Id(), "flam.rest.middlewares.ratelimit")

		bag := container.Bag{}
		testutil.NoError(t, b.(flam.IConfigurableBundle).Config(bag))
		for _, tc := range []struct {
			path string
			want any
		}{
			{rest.MiddlewareConfigPath + "." + ratelimit.Id, container.Bag{factory.ConfigFieldDriver: ratelimit.Driver}},
			{ratelimit.DefaultRateConfigPath, 10.0},
			{ratelimit.DefaultBurstConfigPath, 20},
			{ratelimit.DefaultStoreConfigPath, "memory"},
			{ratelimit.DefaultFailOpenConfigPath, false},
			{ratelimit.DefaultTrustedProxyHeaderConfigPath, ""},
			{ratelimit.DefaultIPv6PrefixConfigPath, 64},
		} {
			t.Run(tc.path, func(t *testing.T) {
				testutil.Equal(t, tc.path, bag.Get(tc.path), tc.want)
			})
		}
	})

	t.Run("should declare the constants", func(t *testing.T) {
		testutil.Equal(t, "Id", ratelimit.Id, "ratelimit")
		testutil.Equal(t, "Driver", ratelimit.Driver, "flam.rest.middlewares.driver.ratelimit")
		testutil.Equal(t, "ConfigFieldStore", ratelimit.ConfigFieldStore, "store")
		testutil.Equal(t, "ConfigFieldFailOpen", ratelimit.ConfigFieldFailOpen, "fail_open")
		testutil.Equal(t, "ErrorFieldStore", ratelimit.ErrorFieldStore, "store")
		for _, c := range []struct {
			sentinel error
			text     string
		}{
			{ratelimit.ErrInvalidField, "invalid ratelimit rest middleware field"},
			{ratelimit.ErrNoFactory, "no rate limit store factory"},
			{ratelimit.ErrStoreUnavailable, "unable to get ratelimit rest middleware store"},
			{ratelimit.ErrRateLimited, "rate limit exceeded"},
			{ratelimit.ErrStore, "rate limit store unavailable"},
		} {
			testutil.Equal(t, "sentinel", c.sentinel.Error(), c.text)
		}
		for got, want := range map[string]string{
			ratelimit.DefaultRateConfigPath:               "flam.rest.defaults.middlewares.ratelimit.rate",
			ratelimit.DefaultBurstConfigPath:              "flam.rest.defaults.middlewares.ratelimit.burst",
			ratelimit.DefaultStoreConfigPath:              "flam.rest.defaults.middlewares.ratelimit.store",
			ratelimit.DefaultFailOpenConfigPath:           "flam.rest.defaults.middlewares.ratelimit.fail_open",
			ratelimit.DefaultTrustedProxyHeaderConfigPath: "flam.rest.defaults.middlewares.ratelimit.trusted_proxy_header",
			ratelimit.DefaultIPv6PrefixConfigPath:         "flam.rest.defaults.middlewares.ratelimit.ipv6_prefix",
		} {
			testutil.Equal(t, "path", got, want)
		}
	})

	t.Run("should fail to configure over a scalar", func(t *testing.T) {
		b := ratelimit.NewBundle()
		if err := b.(flam.IConfigurableBundle).Config(container.Bag{"flam": "scalar"}); err == nil {
			t.Fatal("Config() did not fail")
		}
	})
}

func Test_Ratelimit_Create(t *testing.T) {
	t.Run("should create the middleware of each rate type", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			fields container.Bag
		}{
			{"defaults", container.Bag{}},
			{"float", container.Bag{ratelimit.ConfigFieldRate: 0.5}},
			{"int", container.Bag{ratelimit.ConfigFieldRate: 3}},
			{"int64", container.Bag{ratelimit.ConfigFieldRate: int64(3)}},
			{"prefixes", container.Bag{ratelimit.ConfigFieldIPv6Prefix: 0, ratelimit.ConfigFieldBurst: 1}},
			{"store", container.Bag{ratelimit.ConfigFieldStore: "failing", ratelimit.ConfigFieldFailOpen: true}},
			{"longest refill", container.Bag{ratelimit.ConfigFieldRate: 1e-9, ratelimit.ConfigFieldBurst: 3}},
			{"header", container.Bag{ratelimit.ConfigFieldTrustedProxyHeader: "X-Forwarded-For", ratelimit.ConfigFieldIPv6Prefix: 128}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				m, err := createRatelimit(t, tc.fields, nil, testutil.NewClock(epoch))
				if err != nil {
					t.Fatalf("error = %v", err)
				}
				testutil.Equal(t, "Id()", m.Id(), "main")
			})
		}
	})

	t.Run("should fail on an invalid field", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			fields container.Bag
			values map[string]any
			field  string
		}{
			{"rate type", container.Bag{ratelimit.ConfigFieldRate: "10"}, nil, ratelimit.ConfigFieldRate},
			{"rate zero", container.Bag{ratelimit.ConfigFieldRate: 0}, nil, ratelimit.ConfigFieldRate},
			{"rate negative", container.Bag{ratelimit.ConfigFieldRate: -1.5}, nil, ratelimit.ConfigFieldRate},
			{"rate infinite", container.Bag{ratelimit.ConfigFieldRate: math.Inf(1)}, nil, ratelimit.ConfigFieldRate},
			{"rate nan", container.Bag{ratelimit.ConfigFieldRate: math.NaN()}, nil, ratelimit.ConfigFieldRate},
			{"rate default", container.Bag{}, map[string]any{ratelimit.DefaultRateConfigPath: int64(0)}, ratelimit.ConfigFieldRate},
			{"burst type", container.Bag{ratelimit.ConfigFieldBurst: 1.0}, nil, ratelimit.ConfigFieldBurst},
			{"burst zero", container.Bag{ratelimit.ConfigFieldBurst: 0}, nil, ratelimit.ConfigFieldBurst},
			{"refill over a century", container.Bag{ratelimit.ConfigFieldRate: 1e-9, ratelimit.ConfigFieldBurst: 4}, nil, ratelimit.ConfigFieldRate},
			{"refill of a subnormal rate", container.Bag{ratelimit.ConfigFieldRate: 5e-324}, nil, ratelimit.ConfigFieldRate},
			{"store type", container.Bag{ratelimit.ConfigFieldStore: 1}, nil, ratelimit.ConfigFieldStore},
			{"store empty", container.Bag{ratelimit.ConfigFieldStore: ""}, nil, ratelimit.ConfigFieldStore},
			{"fail open type", container.Bag{ratelimit.ConfigFieldFailOpen: "true"}, nil, ratelimit.ConfigFieldFailOpen},
			{"header", container.Bag{ratelimit.ConfigFieldTrustedProxyHeader: true}, nil, ratelimit.ConfigFieldTrustedProxyHeader},
			{"prefix type", container.Bag{ratelimit.ConfigFieldIPv6Prefix: "64"}, nil, ratelimit.ConfigFieldIPv6Prefix},
			{"prefix low", container.Bag{ratelimit.ConfigFieldIPv6Prefix: -1}, nil, ratelimit.ConfigFieldIPv6Prefix},
			{"prefix high", container.Bag{ratelimit.ConfigFieldIPv6Prefix: 129}, nil, ratelimit.ConfigFieldIPv6Prefix},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := createRatelimit(t, tc.fields, tc.values, testutil.NewClock(epoch))
				if err == nil {
					t.Fatal("error = nil")
				}
				testutil.Error(t, errors.Unwrap(err), ratelimit.ErrInvalidField,
					"unable to create ratelimit rest middleware: invalid ratelimit rest middleware field",
					map[string]any{ratelimit.ErrorFieldID: "main", ratelimit.ErrorFieldField: tc.field})
			})
		}
	})

	t.Run("should fail on an unknown store", func(t *testing.T) {
		_, err := createRatelimit(t, container.Bag{ratelimit.ConfigFieldStore: "unknown"}, nil, testutil.NewClock(epoch))
		if !errors.Is(err, ratelimit.ErrStoreUnavailable) || !errors.Is(err, factory.ErrUnknownID) {
			t.Fatalf("error = %v, want ratelimit.ErrStoreUnavailable and factory.ErrUnknownID", err)
		}
		var e *flam.Error
		errors.As(errors.Unwrap(err), &e)
		testutil.Context(t, e, map[string]any{ratelimit.ErrorFieldID: "main", ratelimit.ErrorFieldStore: "unknown"})
	})

	t.Run("should fail without store factory", func(t *testing.T) {
		_, err := create(t, ratelimit.NewBundle(), ratelimit.Driver, container.Bag{}, nil, deps{})
		testutil.Error(t, errors.Unwrap(err), ratelimit.ErrNoFactory,
			"unable to create ratelimit rest middleware: no rate limit store factory",
			map[string]any{ratelimit.ErrorFieldID: "main", ratelimit.ErrorFieldStore: "memory"})
	})
}

func Test_Ratelimit(t *testing.T) {
	limiter := func(t *testing.T, fields container.Bag, clock flam.IClock) []flam.IRestMiddleware {
		t.Helper()
		m, err := createRatelimit(t, fields, nil, clock)
		testutil.NoError(t, err)
		return []flam.IRestMiddleware{principalSetter{}, m}
	}

	t.Run("should serve the burst, then answer with a 429 until a token is back", func(t *testing.T) {
		clock := testutil.NewClock(epoch)
		mws := limiter(t, container.Bag{ratelimit.ConfigFieldRate: 0.25, ratelimit.ConfigFieldBurst: 2}, clock)
		from := func() *http.Request { return ratelimitFrom("10.0.0.1:4321") }

		assertAllowed(t, "burst", mws, from(), from())
		assertLimited(t, mws, from(), "4")
		clock.Advance(time.Second)
		assertLimited(t, mws, from(), "3")
		clock.Advance(2500 * time.Millisecond)
		assertLimited(t, mws, from(), "1")
		clock.Advance(500 * time.Millisecond)
		assertAllowed(t, "refilled", mws, from())
		assertLimited(t, mws, from(), "4")
	})

	t.Run("should round the Retry-After up to a whole second", func(t *testing.T) {
		clock := testutil.NewClock(epoch)
		mws := limiter(t, container.Bag{ratelimit.ConfigFieldRate: 10, ratelimit.ConfigFieldBurst: 1}, clock)
		assertAllowed(t, "first", mws, ratelimitFrom("10.0.0.1:1"))
		assertLimited(t, mws, ratelimitFrom("10.0.0.1:1"), "1")
		clock.Advance(100 * time.Millisecond)
		assertAllowed(t, "refilled", mws, ratelimitFrom("10.0.0.1:1"))
	})

	t.Run("should cap the Retry-After to a year", func(t *testing.T) {
		clock := testutil.NewClock(epoch)
		mws := limiter(t, container.Bag{ratelimit.ConfigFieldRate: 1e-9, ratelimit.ConfigFieldBurst: 1}, clock)
		assertAllowed(t, "first", mws, ratelimitFrom("10.0.0.1:1"))
		assertLimited(t, mws, ratelimitFrom("10.0.0.1:1"), "31536000")
		clock.Advance(1000 * time.Hour)
		assertLimited(t, mws, ratelimitFrom("10.0.0.1:1"), "31536000")
	})

	t.Run("should limit each client apart", func(t *testing.T) {
		clock := testutil.NewClock(epoch)
		mws := limiter(t, container.Bag{ratelimit.ConfigFieldRate: 1, ratelimit.ConfigFieldBurst: 1}, clock)

		assertAllowed(t, "first ip", mws, ratelimitFrom("10.0.0.1:1"))
		assertLimited(t, mws, ratelimitFrom("10.0.0.1:2"), "1")
		assertLimited(t, mws, ratelimitFrom("[::ffff:10.0.0.1]:3"), "1")
		assertAllowed(t, "other ip", mws, ratelimitFrom("10.0.0.2:1"))
		assertAllowed(t, "principal", mws, ratelimitFrom("10.0.0.1:1", "X-Principal", "alice"))
		assertLimited(t, mws, ratelimitFrom("10.0.0.3:1", "X-Principal", "alice"), "1")
		assertAllowed(t, "other principal", mws, ratelimitFrom("10.0.0.1:1", "X-Principal", "bob"))
		assertAllowed(t, "principal named as an ip key", mws, ratelimitFrom("10.0.0.9:1", "X-Principal", "10.0.0.2"))
	})

	t.Run("should limit the remote addresses without port or ip", func(t *testing.T) {
		clock := testutil.NewClock(epoch)
		mws := limiter(t, container.Bag{ratelimit.ConfigFieldRate: 1, ratelimit.ConfigFieldBurst: 1}, clock)

		assertAllowed(t, "no port", mws, ratelimitFrom("10.0.0.1"))
		assertLimited(t, mws, ratelimitFrom("10.0.0.1:80"), "1")
		assertAllowed(t, "not an ip", mws, ratelimitFrom("@pipe"))
		assertLimited(t, mws, ratelimitFrom("@pipe"), "1")
		assertAllowed(t, "empty", mws, ratelimitFrom(""))
		assertLimited(t, mws, ratelimitFrom(""), "1")
	})

	t.Run("should limit an ipv6 client by its prefix", func(t *testing.T) {
		clock := testutil.NewClock(epoch)
		mws := limiter(t, container.Bag{ratelimit.ConfigFieldRate: 1, ratelimit.ConfigFieldBurst: 1}, clock)
		assertAllowed(t, "first", mws, ratelimitFrom("[2001:db8:1:2::1]:1"))
		assertLimited(t, mws, ratelimitFrom("[2001:db8:1:2:ffff::9]:1"), "1")
		assertLimited(t, mws, ratelimitFrom("[2001:db8:1:2::1%eth0]:1"), "1")
		assertAllowed(t, "other prefix", mws, ratelimitFrom("[2001:db8:1:3::1]:1"))
	})

	t.Run("should limit each ipv6 address apart with a prefix of 128", func(t *testing.T) {
		clock := testutil.NewClock(epoch)
		mws := limiter(t, container.Bag{ratelimit.ConfigFieldRate: 1, ratelimit.ConfigFieldBurst: 1, ratelimit.ConfigFieldIPv6Prefix: 128}, clock)
		assertAllowed(t, "full", mws, ratelimitFrom("[2001:db8:1:2::1]:1"), ratelimitFrom("[2001:db8:1:2::2]:1"))
		assertLimited(t, mws, ratelimitFrom("[2001:db8:1:2::1]:2"), "1")
	})

	t.Run("should ignore the proxy header unless trusted", func(t *testing.T) {
		clock := testutil.NewClock(epoch)
		mws := limiter(t, container.Bag{ratelimit.ConfigFieldRate: 1, ratelimit.ConfigFieldBurst: 1}, clock)
		assertAllowed(t, "first", mws, ratelimitFrom("10.0.0.1:1", "X-Forwarded-For", "1.1.1.1"))
		assertLimited(t, mws, ratelimitFrom("10.0.0.1:1", "X-Forwarded-For", "2.2.2.2"), "1")
	})

	t.Run("should take the last ip of the trusted proxy header", func(t *testing.T) {
		clock := testutil.NewClock(epoch)
		mws := limiter(t, container.Bag{ratelimit.ConfigFieldRate: 1, ratelimit.ConfigFieldBurst: 1, ratelimit.ConfigFieldTrustedProxyHeader: "X-Forwarded-For"}, clock)
		proxy := "192.168.0.1:1"

		assertAllowed(t, "client", mws, ratelimitFrom(proxy, "X-Forwarded-For", "1.1.1.1"))
		assertLimited(t, mws, ratelimitFrom(proxy, "X-Forwarded-For", "1.1.1.1"), "1")
		assertLimited(t, mws, ratelimitFrom(proxy, "X-Forwarded-For", "9.9.9.9, 1.1.1.1"), "1")
		assertLimited(t, mws, ratelimitFrom(proxy, "X-Forwarded-For", "9.9.9.9", "X-Forwarded-For", " 1.1.1.1 "), "1")
		assertLimited(t, mws, ratelimitFrom(proxy, "X-Forwarded-For", "1.1.1.1:8080"), "1")
		assertAllowed(t, "spoofed first", mws, ratelimitFrom(proxy, "X-Forwarded-For", "1.1.1.1, 2.2.2.2"))

		assertAllowed(t, "no header", mws, ratelimitFrom(proxy))
		assertLimited(t, mws, ratelimitFrom(proxy, "X-Forwarded-For", "garbage"), "1")
		assertLimited(t, mws, ratelimitFrom(proxy, "X-Forwarded-For", "1.1.1.1, "), "1")
		assertLimited(t, mws, ratelimitFrom(proxy, "X-Forwarded-For", ""), "1")

		assertAllowed(t, "ipv6", mws, ratelimitFrom(proxy, "X-Forwarded-For", "2001:db8::1"))
		assertLimited(t, mws, ratelimitFrom(proxy, "X-Forwarded-For", "[2001:db8::2]:443"), "1")
	})

	t.Run("should keep apart the buckets of the middlewares sharing a store", func(t *testing.T) {
		clock := testutil.NewClock(epoch)
		app := testutil.NewApp()
		testutil.NoError(t, app.Provide(func() flam.IClock { return clock }))
		bundles := append([]flam.IBundle{config.NewBundle(), rest.NewBundle(), ratelimit.NewBundle()}, ratelimitStores()...)
		bag := container.Bag{}
		for _, b := range bundles {
			if configurable, ok := b.(flam.IConfigurableBundle); ok {
				testutil.NoError(t, configurable.Config(bag))
			}
			testutil.NoError(t, app.RegisterBundle(b))
		}
		for _, id := range []string{"first", "second"} {
			testutil.NoError(t, bag.Set(rest.MiddlewareConfigPath+"."+id, container.Bag{
				factory.ConfigFieldDriver: ratelimit.Driver, ratelimit.ConfigFieldRate: 1, ratelimit.ConfigFieldBurst: 1,
			}))
		}
		testutil.NoError(t, app.Invoke(func(c flam.IConfig) error { return c.AddDefaults(bag) }))

		var first, second flam.IRestMiddleware
		testutil.NoError(t, app.Invoke(func(f flam.IRestMiddlewareFactory) (err error) {
			if first, err = f.Get("first"); err != nil {
				return err
			}
			second, err = f.Get("second")
			return err
		}))
		assertAllowed(t, "first", []flam.IRestMiddleware{first}, ratelimitFrom("10.0.0.1:1"))
		assertLimited(t, []flam.IRestMiddleware{first}, ratelimitFrom("10.0.0.1:1"), "1")
		assertAllowed(t, "second", []flam.IRestMiddleware{second}, ratelimitFrom("10.0.0.1:1"))
		assertLimited(t, []flam.IRestMiddleware{second}, ratelimitFrom("10.0.0.1:1"), "1")
	})

	t.Run("should answer with a 503 when the store fails", func(t *testing.T) {
		mws := limiter(t, container.Bag{ratelimit.ConfigFieldStore: "failing"}, testutil.NewClock(epoch))
		assertProblem(t, authServe(t, ratelimitFrom("10.0.0.1:1"), mws...), http.StatusServiceUnavailable, "rate limit store unavailable", "Retry-After", "")
	})

	t.Run("should serve the requests when the store fails and the middleware fails open", func(t *testing.T) {
		mws := limiter(t, container.Bag{ratelimit.ConfigFieldStore: "failing", ratelimit.ConfigFieldFailOpen: true}, testutil.NewClock(epoch))
		assertAllowed(t, "fail open", mws, ratelimitFrom("10.0.0.1:1"), ratelimitFrom("10.0.0.1:1"))
	})

	t.Run("should limit the requests matching no endpoint", func(t *testing.T) {
		clock := testutil.NewClock(epoch)
		mws := limiter(t, container.Bag{ratelimit.ConfigFieldRate: 1, ratelimit.ConfigFieldBurst: 1}, clock)
		result := authServe(t, authRequest("/unknown"), mws...)
		testutil.Equal(t, "status", result.rec.Code, http.StatusNotFound)
		assertLimited(t, mws, authRequest("/items/1"), "1")
	})

	t.Run("should take each token once under concurrent use", func(t *testing.T) {
		clock := testutil.NewClock(epoch)
		mws := limiter(t, container.Bag{ratelimit.ConfigFieldRate: 1, ratelimit.ConfigFieldBurst: 10}, clock)
		var wg sync.WaitGroup
		var mu sync.Mutex
		served := map[string]int{}
		for _, remote := range []string{"10.0.0.1:1", "10.0.0.2:1", "10.0.0.3:1", "10.0.0.4:1"} {
			for range 15 {
				wg.Go(func() {
					result := authServe(t, ratelimitFrom(remote), mws...)
					mu.Lock()
					defer mu.Unlock()
					served[result.rec.Header().Get("Retry-After")]++
				})
			}
		}
		wg.Wait()
		testutil.Equal(t, "served", served[""], 40)
		testutil.Equal(t, "limited", served["1"], 20)
	})
}
