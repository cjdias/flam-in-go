package ratelimit

import (
	"math"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/settings"
	flamratelimit "github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
)

// creatorArgs are the dependencies of the creator, taken from the
// container, the store factory only when provided.
type creatorArgs struct {
	dig.In

	Config flam.IConfig
	Stores flam.IRateLimitStoreFactory `optional:"true"`
}

// newCreator returns the [flam.IRestMiddlewareCreator] of the ratelimit
// middlewares, reading the defaults of the missing fields from the
// configuration. It is the provider registered by the bundle returned from
// [NewBundle].
func newCreator(
	args creatorArgs,
) flam.IRestMiddlewareCreator {
	return &creator{
		config: args.Config,
		stores: args.Stores,
	}
}

// creator is the [flam.IRestMiddlewareCreator] of the configurations with
// the [Driver] driver.
type creator struct {
	config flam.IConfig
	stores flam.IRateLimitStoreFactory
}

func (c *creator) Accept(
	bag flam.IBag,
) bool {
	return bag.String(factory.ConfigFieldDriver) == Driver
}

// Create returns the middleware of the rate, the burst, the store, the
// fail open flag, the trusted proxy header and the IPv6 prefix length of
// the configuration, or of their defaults, failing with ErrInvalidField
// for an invalid field, ErrNoFactory without store factory, and
// ErrStoreUnavailable when the store cannot be taken from it.
func (c *creator) Create(
	bag flam.IBag,
) (flam.IRestMiddleware, error) {
	id := bag.String(factory.ConfigFieldId)

	perSecond, ok := creatorRate(c.field(bag, ConfigFieldRate, DefaultRateConfigPath, defaultRate))
	if !ok {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldRate)
	}
	burst, ok := c.field(bag, ConfigFieldBurst, DefaultBurstConfigPath, defaultBurst).(int)
	if !ok || burst < 1 {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldBurst)
	}
	if !flamratelimit.IsValid(flam.RateLimit{Rate: perSecond, Burst: burst}) {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldRate)
	}
	store, ok := c.field(bag, ConfigFieldStore, DefaultStoreConfigPath, defaultStore).(string)
	if !ok || store == "" {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldStore)
	}
	failOpen, ok := c.field(bag, ConfigFieldFailOpen, DefaultFailOpenConfigPath, defaultFailOpen).(bool)
	if !ok {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldFailOpen)
	}
	header, ok := c.field(bag, ConfigFieldTrustedProxyHeader, DefaultTrustedProxyHeaderConfigPath, defaultTrustedProxyHeader).(string)
	if !ok {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldTrustedProxyHeader)
	}
	prefix, ok := c.field(bag, ConfigFieldIPv6Prefix, DefaultIPv6PrefixConfigPath, defaultIPv6Prefix).(int)
	if !ok || prefix < 0 || prefix > 128 {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldIPv6Prefix)
	}

	if c.stores == nil {
		return nil, newErrNoFactory(creatorCreateMessage, id, store)
	}
	s, err := c.stores.Get(store)
	if err != nil {
		return nil, newErrStoreUnavailable(creatorCreateMessage, id, store, err)
	}

	return &middleware{
		id:       id,
		store:    s,
		limit:    flam.RateLimit{Rate: perSecond, Burst: burst},
		failOpen: failOpen,
		header:   header,
		prefix:   prefix,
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

// creatorRate returns the rate of the value, a float64, an int or an
// int64, and whether it is one, finite and over 0.
func creatorRate(
	value any,
) (float64, bool) {
	var perSecond float64
	switch v := value.(type) {
	case float64:
		perSecond = v
	case int:
		perSecond = float64(v)
	case int64:
		perSecond = float64(v)
	}
	return perSecond, perSecond > 0 && !math.IsInf(perSecond, 1)
}

// creatorCreateMessage is the message of the errors returned by Create.
const creatorCreateMessage = "unable to create ratelimit rest middleware"
