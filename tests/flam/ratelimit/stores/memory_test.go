package stores

import (
	"errors"
	"testing"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/memory"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

func Test_Memory(t *testing.T) {
	t.Run("should declare the driver, fields and paths", func(t *testing.T) {
		testutil.Equal(t, "Id", memory.Id, "memory")
		testutil.Equal(t, "Driver", memory.Driver, "flam.ratelimit.stores.driver.memory")
		testutil.Equal(t, "ConfigFieldMaxKeys", memory.ConfigFieldMaxKeys, "max_keys")
		testutil.Equal(t, "DefaultMaxKeysConfigPath", memory.DefaultMaxKeysConfigPath, "flam.ratelimit.defaults.stores.memory.max_keys")
		testutil.Equal(t, "ErrorFieldField", memory.ErrorFieldField, "field")
		for _, c := range []struct {
			sentinel error
			text     string
		}{
			{memory.ErrInvalidField, "invalid memory rate limit store field"},
			{memory.ErrClock, "unable to get memory rate limit store clock"},
		} {
			t.Run(c.text, func(t *testing.T) {
				testutil.Equal(t, "sentinel", c.sentinel.Error(), c.text)
			})
		}
	})

	t.Run("should configure the memory store", func(t *testing.T) {
		b := memory.NewBundle()
		testutil.Equal(t, "Id()", b.Id(), "flam.ratelimit.stores.memory")
		bag := container.Bag{}
		testutil.NoError(t, b.(flam.IConfigurableBundle).Config(bag))
		for _, tc := range []struct {
			path string
			want any
		}{
			{ratelimit.StoreConfigPath + "." + memory.Id, container.Bag{factory.ConfigFieldDriver: memory.Driver}},
			{memory.DefaultMaxKeysConfigPath, 10000},
		} {
			t.Run(tc.path, func(t *testing.T) {
				testutil.Equal(t, tc.path, bag.Get(tc.path), tc.want)
			})
		}
	})

	t.Run("should fail to configure over a scalar", func(t *testing.T) {
		if err := memory.NewBundle().(flam.IConfigurableBundle).Config(container.Bag{"flam": "scalar"}); err == nil {
			t.Fatal("Config() did not fail")
		}
	})

	t.Run("should create the store of the defaults", func(t *testing.T) {
		s, err := newStore(t, container.Bag{factory.ConfigFieldDriver: memory.Driver}, map[string]any{
			memory.DefaultMaxKeysConfigPath: 1,
		}, testutil.NewClock(now), backends{})
		testutil.NoError(t, err)
		testutil.Equal(t, "Id()", s.Id(), "main")
		limit := flam.RateLimit{Rate: 1e-3, Burst: 1}
		assertTakes(t, s, limit, allowed("a"), limited("a", 1000*time.Second), allowed("b"), allowed("a"))
	})

	t.Run("should fail on an invalid field", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			fields container.Bag
			values map[string]any
		}{
			{"max keys type", container.Bag{memory.ConfigFieldMaxKeys: "1"}, nil},
			{"max keys zero", container.Bag{memory.ConfigFieldMaxKeys: 0}, nil},
			{"max keys default", container.Bag{}, map[string]any{memory.DefaultMaxKeysConfigPath: -1}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tc.fields[factory.ConfigFieldDriver] = memory.Driver
				_, err := newStore(t, tc.fields, tc.values, testutil.NewClock(now), backends{})
				testutil.Error(t, errors.Unwrap(err), memory.ErrInvalidField,
					"unable to create memory rate limit store: invalid memory rate limit store field",
					map[string]any{ratelimit.ErrorFieldID: "main", memory.ErrorFieldField: memory.ConfigFieldMaxKeys})
			})
		}
	})

	t.Run("should fail without clock", func(t *testing.T) {
		_, err := newStore(t, container.Bag{factory.ConfigFieldDriver: memory.Driver}, nil, nil, backends{})
		testutil.Error(t, errors.Unwrap(err), memory.ErrClock,
			"unable to create memory rate limit store: unable to get memory rate limit store clock",
			map[string]any{ratelimit.ErrorFieldID: "main"})
	})

	t.Run("should drop the least recently taken bucket over the maximum", func(t *testing.T) {
		h := newHarness(t, memory.Driver, container.Bag{memory.ConfigFieldMaxKeys: 2})
		limit := flam.RateLimit{Rate: 1e-3, Burst: 1}
		wait := 1000 * time.Second

		assertTakes(t, h.first, limit, allowed("a"), allowed("b"), limited("a", wait))
		assertTakes(t, h.first, limit, allowed("c"), limited("a", wait))
		assertTakes(t, h.first, limit, allowed("b"), limited("a", wait))
		assertTakes(t, h.first, limit, allowed("c"))
	})

	t.Run("should drop the buckets full again without losing their state", func(t *testing.T) {
		h := newHarness(t, memory.Driver, container.Bag{memory.ConfigFieldMaxKeys: 2})
		limit := flam.RateLimit{Rate: 1, Burst: 2}

		assertTakes(t, h.first, limit, allowed("a"), allowed("a"), allowed("b"))
		h.clock.Advance(1999 * time.Millisecond)
		assertTakes(t, h.first, limit, allowed("a"), limited("a", time.Millisecond))
		h.clock.Advance(2 * time.Second)
		assertTakes(t, h.first, limit, allowed("c"), allowed("a"), allowed("a"), limited("a", time.Second))
		assertTakes(t, h.first, limit, allowed("c"), limited("c", time.Second))
	})
}
