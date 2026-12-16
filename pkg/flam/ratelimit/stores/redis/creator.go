package redis

import (
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/settings"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/internal/base"
)

// creatorArgs are the dependencies of the creator, taken from the
// container, the connection factory and the clock being optional so that
// the store factory can be created without the redis and clock bundles,
// failing to create the redis stores only.
type creatorArgs struct {
	dig.In

	Config      flam.IConfig
	Connections flam.IRedisConnectionFactory `optional:"true"`
	Clock       flam.IClock                  `optional:"true"`
}

// newCreator returns the [flam.IRateLimitStoreCreator] of the redis
// stores, reading the defaults of the missing fields from the
// configuration. It is the provider registered by the bundle returned from
// [NewBundle].
func newCreator(
	args creatorArgs,
) flam.IRateLimitStoreCreator {
	return &creator{config: args.Config, connections: args.Connections, clock: args.Clock}
}

// creator is the [flam.IRateLimitStoreCreator] of the configurations with
// the [Driver] driver.
type creator struct {
	config      flam.IConfig
	connections flam.IRedisConnectionFactory
	clock       flam.IClock
}

func (c *creator) Accept(
	bag flam.IBag,
) bool {
	return bag.String(factory.ConfigFieldDriver) == Driver
}

// Create returns the store of the fields, failing at the first invalid
// one, over the redis connection of its connection field, taken from the
// connection factory, which keeps owning it.
func (c *creator) Create(
	bag flam.IBag,
) (flam.IRateLimitStore, error) {
	id := bag.String(factory.ConfigFieldId)

	connection, ok := settings.Field(c.config, bag, ConfigFieldConnection, DefaultConnectionConfigPath, defaultConnection).(string)
	if !ok || connection == "" {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldConnection)
	}
	prefix, ok := settings.Field(c.config, bag, ConfigFieldPrefix, DefaultPrefixConfigPath, defaultPrefix).(string)
	if !ok {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldPrefix)
	}
	if c.clock == nil {
		return nil, newErrClock(creatorCreateMessage, id)
	}

	var conn flam.IRedisConnection
	var err error
	if c.connections == nil {
		err = errNoFactory
	} else {
		conn, err = c.connections.Get(connection)
	}
	if err != nil {
		return nil, newErrConnection(creatorCreateMessage, id, connection, err)
	}
	return base.NewStore(id, &backend{conn: conn, prefix: prefix}, c.clock), nil
}

// creatorCreateMessage is the message of the errors returned by Create.
const creatorCreateMessage = "unable to create redis rate limit store"
