package stores

import (
	"context"
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/memory"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

func Test_Stores_Bundle(t *testing.T) {
	t.Run("should register the bundle of every store driver", func(t *testing.T) {
		b := stores.NewBundle()
		testutil.Equal(t, "Id()", b.Id(), "flam.ratelimit.stores")
		app := testutil.NewApp()
		testutil.NoError(t, b.Register(app))
		for _, id := range []string{"flam.ratelimit.stores.memory", "flam.ratelimit.stores.redis", "flam.ratelimit.stores.database"} {
			t.Run(id, func(t *testing.T) {
				testutil.Equal(t, "HasBundle()", app.HasBundle(id), true)
			})
		}
	})
}

func Test_Stores(t *testing.T) {
	for _, driver := range drivers {
		t.Run(driver, func(t *testing.T) {
			t.Run("should take the burst, then report the wait until a token is back", func(t *testing.T) {
				h := newHarness(t, driver, nil)
				limit := flam.RateLimit{Rate: 0.25, Burst: 2}

				assertTakes(t, h.first, limit, allowed("a"), allowed("a"), limited("a", 4*time.Second))
				h.clock.Advance(time.Second)
				assertTakes(t, h.first, limit, limited("a", 3*time.Second))
				h.clock.Advance(2500 * time.Millisecond)
				assertTakes(t, h.first, limit, limited("a", 500*time.Millisecond))
				h.clock.Advance(500 * time.Millisecond)
				assertTakes(t, h.first, limit, allowed("a"), limited("a", 4*time.Second))
			})

			t.Run("should take the whole burst at once under a rate of an uneven interval", func(t *testing.T) {
				h := newHarness(t, driver, nil)
				for _, tc := range []struct {
					name  string
					limit flam.RateLimit
					wait  time.Duration
				}{
					{"3 per second, burst 2", flam.RateLimit{Rate: 3, Burst: 2}, 333334 * time.Microsecond},
					{"3 per second, burst 3", flam.RateLimit{Rate: 3, Burst: 3}, 333334 * time.Microsecond},
					{"7 per second, burst 7", flam.RateLimit{Rate: 7, Burst: 7}, 142858 * time.Microsecond},
					{"10 per second, burst 10", flam.RateLimit{Rate: 10, Burst: 10}, 100 * time.Millisecond},
					{"100 per second, burst 100", flam.RateLimit{Rate: 100, Burst: 100}, 10 * time.Millisecond},
				} {
					t.Run(tc.name, func(t *testing.T) {
						takes := []take{}
						for range tc.limit.Burst {
							takes = append(takes, allowed(tc.name))
						}
						assertTakes(t, h.first, tc.limit, append(takes, limited(tc.name, tc.wait))...)
					})
				}
			})

			t.Run("should keep the buckets of the keys apart", func(t *testing.T) {
				h := newHarness(t, driver, nil)
				limit := flam.RateLimit{Rate: 1, Burst: 1}
				assertTakes(t, h.first, limit, allowed("a"), limited("a", time.Second), allowed("b"), allowed("c"), limited("b", time.Second))
			})

			t.Run("should share the buckets of the keys between the stores of the backend", func(t *testing.T) {
				h := newHarness(t, driver, nil)
				limit := flam.RateLimit{Rate: 1, Burst: 2}
				assertTakes(t, h.first, limit, allowed("a"))
				assertTakes(t, h.second, limit, allowed("a"), limited("a", time.Second))
				assertTakes(t, h.first, limit, limited("a", time.Second))
			})

			t.Run("should refill a bucket full again", func(t *testing.T) {
				h := newHarness(t, driver, nil)
				limit := flam.RateLimit{Rate: 1, Burst: 2}
				assertTakes(t, h.first, limit, allowed("a"), allowed("a"))
				h.clock.Advance(2 * time.Second)
				assertTakes(t, h.first, limit, allowed("a"), allowed("a"), limited("a", time.Second))
				h.clock.Advance(time.Hour)
				assertTakes(t, h.first, limit, allowed("a"), allowed("a"), limited("a", time.Second))
			})

			t.Run("should report a wait of the longest refill", func(t *testing.T) {
				h := newHarness(t, driver, nil)
				limit := flam.RateLimit{Rate: 1e-9, Burst: 1}
				assertTakes(t, h.first, limit, allowed("a"))
				ok, wait, err := h.first.Take(t.Context(), "a", limit)
				testutil.NoError(t, err)
				testutil.Equal(t, "allowed", ok, false)
				if diff := wait - 1e9*time.Second; diff < -time.Millisecond || diff > time.Millisecond {
					t.Fatalf("wait = %v, want 1e9s", wait)
				}
			})

			t.Run("should take each token once under concurrent use", func(t *testing.T) {
				h := newHarness(t, driver, nil)
				limit := flam.RateLimit{Rate: 1, Burst: 10}
				var wg sync.WaitGroup
				var mu sync.Mutex
				counts := map[bool]int{}
				for _, key := range []string{"a", "b", "c", "d"} {
					for i := range 15 {
						wg.Go(func() {
							s := h.first
							if i%2 == 1 {
								s = h.second
							}
							ok, _, err := s.Take(context.Background(), key, limit)
							mu.Lock()
							defer mu.Unlock()
							if err != nil {
								t.Errorf("Take() = %v", err)
							}
							counts[ok]++
						})
					}
				}
				wg.Wait()
				testutil.Equal(t, "allowed", counts[true], 40)
				testutil.Equal(t, "limited", counts[false], 20)
			})

			t.Run("should fail on an empty key", func(t *testing.T) {
				h := newHarness(t, driver, nil)
				_, _, err := h.first.Take(t.Context(), "", flam.RateLimit{Rate: 1, Burst: 1})
				testutil.Error(t, err, ratelimit.ErrInvalidKey,
					"unable to take rate limit token: invalid rate limit key",
					map[string]any{ratelimit.ErrorFieldID: "first", ratelimit.ErrorFieldKey: ""})
			})

			t.Run("should fail on an invalid limit", func(t *testing.T) {
				h := newHarness(t, driver, nil)
				for _, tc := range []struct {
					name  string
					limit flam.RateLimit
				}{
					{"zero rate", flam.RateLimit{Rate: 0, Burst: 1}},
					{"negative rate", flam.RateLimit{Rate: -1, Burst: 1}},
					{"nan rate", flam.RateLimit{Rate: math.NaN(), Burst: 1}},
					{"infinite rate", flam.RateLimit{Rate: math.Inf(1), Burst: 1}},
					{"zero burst", flam.RateLimit{Rate: 1, Burst: 0}},
					{"refill over a century", flam.RateLimit{Rate: 1e-9, Burst: 4}},
					{"subnormal rate", flam.RateLimit{Rate: 5e-324, Burst: 1}},
				} {
					t.Run(tc.name, func(t *testing.T) {
						_, _, err := h.first.Take(t.Context(), "a", tc.limit)
						testutil.Error(t, err, ratelimit.ErrInvalidLimit,
							"unable to take rate limit token: invalid rate limit",
							map[string]any{ratelimit.ErrorFieldID: "first", ratelimit.ErrorFieldKey: "a"})
					})
				}
			})

			t.Run("should fail with the error of a done context", func(t *testing.T) {
				h := newHarness(t, driver, nil)
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				_, _, err := h.first.Take(ctx, "a", flam.RateLimit{Rate: 1, Burst: 1})
				if !errors.Is(err, ratelimit.ErrStorage) || !errors.Is(err, context.Canceled) {
					t.Fatalf("Take() = %v, want ratelimit.ErrStorage and context.Canceled", err)
				}
				var e *flam.Error
				errors.As(err, &e)
				testutil.Context(t, e, map[string]any{ratelimit.ErrorFieldID: "first", ratelimit.ErrorFieldKey: "a"})
			})

			t.Run("should take a nil context as the background one", func(t *testing.T) {
				h := newHarness(t, driver, nil)
				// a nil context, documented as the background one
				var ctx context.Context
				ok, _, err := h.first.Take(ctx, "a", flam.RateLimit{Rate: 1, Burst: 1})
				testutil.NoError(t, err)
				testutil.Equal(t, "allowed", ok, true)
			})
		})
	}
}

func Test_Stores_Create(t *testing.T) {
	t.Run("should fail on an unknown driver", func(t *testing.T) {
		_, err := newStore(t, container.Bag{"driver": "unknown"}, nil, testutil.NewClock(now), backends{})
		if err == nil {
			t.Fatal("Get() = nil")
		}
	})

	t.Run("should tell the valid limits", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			limit flam.RateLimit
			want  bool
		}{
			{"rate and burst", flam.RateLimit{Rate: 3, Burst: 3}, true},
			{"rate over a million", flam.RateLimit{Rate: 1e9, Burst: 1}, true},
			{"refill of a century", flam.RateLimit{Rate: 1e-9, Burst: 3}, true},
			{"zero rate", flam.RateLimit{Rate: 0, Burst: 1}, false},
			{"nan rate", flam.RateLimit{Rate: math.NaN(), Burst: 1}, false},
			{"infinite rate", flam.RateLimit{Rate: math.Inf(1), Burst: 1}, false},
			{"zero burst", flam.RateLimit{Rate: 1, Burst: 0}, false},
			{"refill over a century", flam.RateLimit{Rate: 1e-9, Burst: 4}, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				testutil.Equal(t, "IsValid()", ratelimit.IsValid(tc.limit), tc.want)
			})
		}
	})

	t.Run("should declare the paths, groups and fields", func(t *testing.T) {
		testutil.Equal(t, "StoreConfigPath", ratelimit.StoreConfigPath, "flam.ratelimit.stores")
		testutil.Equal(t, "StoreDefaultsConfigPath", ratelimit.StoreDefaultsConfigPath, "flam.ratelimit.defaults.stores")
		testutil.Equal(t, "StoreCreatorGroup", ratelimit.StoreCreatorGroup, "flam.ratelimit.stores.creator")
		testutil.Equal(t, "ErrorFieldID", ratelimit.ErrorFieldID, "id")
		testutil.Equal(t, "ErrorFieldKey", ratelimit.ErrorFieldKey, "key")
		testutil.Equal(t, "MaxRefill", ratelimit.MaxRefill, 876000*time.Hour)
		for _, c := range []struct {
			sentinel error
			text     string
		}{
			{ratelimit.ErrInvalidKey, "invalid rate limit key"},
			{ratelimit.ErrInvalidLimit, "invalid rate limit"},
			{ratelimit.ErrStorage, "rate limit storage failure"},
		} {
			t.Run(c.text, func(t *testing.T) {
				testutil.Equal(t, "sentinel", c.sentinel.Error(), c.text)
			})
		}
	})

	t.Run("should close the factory with the application", func(t *testing.T) {
		app := newApp(t, nil, testutil.NewClock(now), backends{})
		b := ratelimit.NewBundle()
		testutil.Equal(t, "Id()", b.Id(), "flam.ratelimit")
		testutil.NoError(t, b.(flam.IClosableBundle).Close(app))
		testutil.NoError(t, app.Invoke(func(f flam.IRateLimitStoreFactory) {
			testutil.Equal(t, "Available()", len(f.Available()), 0)
		}))
	})

	t.Run("should create the memory store configured by its bundle", func(t *testing.T) {
		app := newApp(t, nil, testutil.NewClock(now), backends{})
		testutil.NoError(t, app.Invoke(func(f flam.IRateLimitStoreFactory) error {
			s, err := f.Get(memory.Id)
			if err == nil {
				testutil.Equal(t, "Id()", s.Id(), "memory")
			}
			return err
		}))
	})
}
