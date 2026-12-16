package database

import (
	"go.uber.org/dig"
	"gorm.io/plugin/dbresolver"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/settings"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/internal/base"
)

// creatorArgs are the dependencies of the creator, taken from the
// container, the connection factory and the clock being optional so that
// the store factory can be created without the database and clock
// bundles, failing to create the database stores only.
type creatorArgs struct {
	dig.In

	Config      flam.IConfig
	Connections flam.IDatabaseConnectionFactory `optional:"true"`
	Clock       flam.IClock                     `optional:"true"`
}

// newCreator returns the [flam.IRateLimitStoreCreator] of the database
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
	connections flam.IDatabaseConnectionFactory
	clock       flam.IClock
}

func (c *creator) Accept(
	bag flam.IBag,
) bool {
	return bag.String(factory.ConfigFieldDriver) == Driver
}

// Create returns the store of the fields, failing at the first invalid
// one, over the database connection of its connection field, taken from
// the connection factory, which keeps owning it, after creating or
// updating its table unless its migrate field is false.
func (c *creator) Create(
	bag flam.IBag,
) (flam.IRateLimitStore, error) {
	id := bag.String(factory.ConfigFieldId)

	connection, ok := settings.Field(c.config, bag, ConfigFieldConnection, DefaultConnectionConfigPath, defaultConnection).(string)
	if !ok || connection == "" {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldConnection)
	}
	migrate, ok := settings.Field(c.config, bag, ConfigFieldMigrate, DefaultMigrateConfigPath, defaultMigrate).(bool)
	if !ok {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldMigrate)
	}
	cleanup, ok := settings.Duration(settings.Field(c.config, bag, ConfigFieldCleanup, DefaultCleanupConfigPath, defaultCleanup))
	if !ok || cleanup == 0 {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldCleanup)
	}
	if c.clock == nil {
		return nil, newErrClock(creatorCreateMessage, id)
	}

	var conn flam.IDatabaseConnection
	var err error
	if c.connections == nil {
		err = errNoFactory
	} else {
		conn, err = c.connections.Get(connection)
	}
	if err != nil {
		return nil, newErrConnection(creatorCreateMessage, id, connection, err)
	}
	if migrate {
		if err := conn.Clauses(dbresolver.Write).AutoMigrate(&Row{}); err != nil {
			return nil, newErrMigrateStore(creatorCreateMessage, id, connection, err)
		}
	}
	return base.NewStore(id, &backend{conn: conn, cleanup: cleanup}, c.clock), nil
}

// creatorCreateMessage is the message of the errors returned by Create.
const creatorCreateMessage = "unable to create database rate limit store"
