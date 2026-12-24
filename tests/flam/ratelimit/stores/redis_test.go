package stores

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/redis"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// replyHook is a redis hook answering the scripts with its reply, without
// running them.
type replyHook struct {
	reply []any
}

func (h replyHook) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (h replyHook) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		if c, ok := cmd.(*goredis.Cmd); ok && (cmd.Name() == "evalsha" || cmd.Name() == "eval") {
			c.SetVal(h.reply)
			return nil
		}
		return next(ctx, cmd)
	}
}

func (h replyHook) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}

func Test_Redis(t *testing.T) {
	t.Run("should declare the driver, fields and paths", func(t *testing.T) {
		testutil.Equal(t, "Driver", redis.Driver, "flam.ratelimit.stores.driver.redis")
		testutil.Equal(t, "ConfigFieldConnection", redis.ConfigFieldConnection, "connection")
		testutil.Equal(t, "ConfigFieldPrefix", redis.ConfigFieldPrefix, "prefix")
		testutil.Equal(t, "DefaultConnectionConfigPath", redis.DefaultConnectionConfigPath, "flam.ratelimit.defaults.stores.redis.connection")
		testutil.Equal(t, "DefaultPrefixConfigPath", redis.DefaultPrefixConfigPath, "flam.ratelimit.defaults.stores.redis.prefix")
		testutil.Equal(t, "ErrorFieldField", redis.ErrorFieldField, "field")
		testutil.Equal(t, "ErrorFieldConnection", redis.ErrorFieldConnection, "connection")
		for _, c := range []struct {
			sentinel error
			text     string
		}{
			{redis.ErrInvalidField, "invalid redis rate limit store field"},
			{redis.ErrConnection, "unable to get redis rate limit store connection"},
			{redis.ErrClock, "unable to get redis rate limit store clock"},
		} {
			t.Run(c.text, func(t *testing.T) {
				testutil.Equal(t, "sentinel", c.sentinel.Error(), c.text)
			})
		}
	})

	t.Run("should hold the buckets under the keys of the prefix until full again", func(t *testing.T) {
		h := newHarness(t, redis.Driver, nil)
		limit := flam.RateLimit{Rate: 0.5, Burst: 3}
		assertTakes(t, h.first, limit, allowed("a"), allowed("a"))

		value, err := h.server.Get("test:a")
		testutil.NoError(t, err)
		testutil.Equal(t, "value", value, strconv.FormatInt(now.Add(4*time.Second).UnixMicro(), 10))
		testutil.Equal(t, "TTL", h.server.TTL("test:a"), 4*time.Second)

		h.server.FastForward(4 * time.Second)
		testutil.Equal(t, "Exists", h.server.Exists("test:a"), false)
	})

	t.Run("should create the store of the defaults", func(t *testing.T) {
		clock := testutil.NewClock(now)
		s, err := newStore(t, container.Bag{factory.ConfigFieldDriver: redis.Driver}, map[string]any{
			redis.DefaultConnectionConfigPath: "main",
			redis.DefaultPrefixConfigPath:     "",
		}, clock, backends{redis: true})
		testutil.NoError(t, err)
		testutil.Equal(t, "Id()", s.Id(), "main")
		assertTakes(t, s, flam.RateLimit{Rate: 1, Burst: 1}, allowed("a"), limited("a", time.Second))

		_, err = newStore(t, container.Bag{factory.ConfigFieldDriver: redis.Driver}, nil, clock, backends{redis: true})
		if !errors.Is(err, redis.ErrConnection) || !errors.Is(err, factory.ErrUnknownID) {
			t.Fatalf("Get() = %v, want redis.ErrConnection and factory.ErrUnknownID", err)
		}
		var e *flam.Error
		errors.As(errors.Unwrap(err), &e)
		testutil.Context(t, e, map[string]any{ratelimit.ErrorFieldID: "main", redis.ErrorFieldConnection: "default"})
	})

	t.Run("should fail on an invalid field", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			fields container.Bag
			field  string
		}{
			{"connection type", container.Bag{redis.ConfigFieldConnection: 1}, redis.ConfigFieldConnection},
			{"connection empty", container.Bag{redis.ConfigFieldConnection: ""}, redis.ConfigFieldConnection},
			{"prefix type", container.Bag{redis.ConfigFieldPrefix: 1}, redis.ConfigFieldPrefix},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tc.fields[factory.ConfigFieldDriver] = redis.Driver
				_, err := newStore(t, tc.fields, nil, testutil.NewClock(now), backends{redis: true})
				testutil.Error(t, errors.Unwrap(err), redis.ErrInvalidField,
					"unable to create redis rate limit store: invalid redis rate limit store field",
					map[string]any{ratelimit.ErrorFieldID: "main", redis.ErrorFieldField: tc.field})
			})
		}
	})

	t.Run("should fail without clock", func(t *testing.T) {
		_, err := newStore(t, container.Bag{factory.ConfigFieldDriver: redis.Driver}, nil, nil, backends{redis: true})
		testutil.Error(t, errors.Unwrap(err), redis.ErrClock,
			"unable to create redis rate limit store: unable to get redis rate limit store clock",
			map[string]any{ratelimit.ErrorFieldID: "main"})
	})

	t.Run("should fail without connection factory", func(t *testing.T) {
		_, err := newStore(t, container.Bag{factory.ConfigFieldDriver: redis.Driver}, nil, testutil.NewClock(now), backends{})
		if !errors.Is(err, redis.ErrConnection) {
			t.Fatalf("Get() = %v, want redis.ErrConnection", err)
		}
		testutil.Equal(t, "cause", errors.Unwrap(err).Error(),
			"unable to create redis rate limit store: unable to get redis rate limit store connection: no redis connection factory, register the redis bundle")
	})

	t.Run("should fail with an unexpected script reply", func(t *testing.T) {
		h := newHarness(t, redis.Driver, nil)
		h.redis.AddHook(replyHook{reply: []any{int64(1)}})
		_, _, err := h.first.Take(t.Context(), "a", flam.RateLimit{Rate: 1, Burst: 1})
		testutil.Error(t, err, ratelimit.ErrStorage,
			"unable to take rate limit token: rate limit storage failure: unexpected rate limit script reply",
			map[string]any{ratelimit.ErrorFieldID: "first", ratelimit.ErrorFieldKey: "a"})
	})

	t.Run("should fail with the error of the server", func(t *testing.T) {
		h := newHarness(t, redis.Driver, nil)
		h.server.SetError("down")
		_, _, err := h.first.Take(t.Context(), "a", flam.RateLimit{Rate: 1, Burst: 1})
		if !errors.Is(err, ratelimit.ErrStorage) {
			t.Fatalf("Take() = %v, want ratelimit.ErrStorage", err)
		}
	})
}
