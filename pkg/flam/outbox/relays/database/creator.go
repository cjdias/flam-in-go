package database

import (
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/poller"
	"github.com/cjdias/flam-in-go/pkg/flam/outbox"
	"github.com/cjdias/flam-in-go/pkg/flam/outbox/relays/internal/base"
)

// creatorArgs are the dependencies of the creator, taken from the
// container, the connection and broker factories being optional so that
// the creator fails with an error telling which bundle is missing, and the
// logger optional so that the relays log nothing without one.
type creatorArgs struct {
	dig.In

	Config      flam.IConfig
	Clock       flam.IClock
	Connections flam.IDatabaseConnectionFactory `optional:"true"`
	Brokers     flam.IBrokerFactory             `optional:"true"`
	Logger      flam.ILogger                    `optional:"true"`
}

// newCreator returns the [flam.IOutboxRelayCreator] of the database
// relays, reading the defaults of the missing fields from the
// configuration. It is the provider registered by the bundle returned
// from [NewBundle].
func newCreator(
	args creatorArgs,
) flam.IOutboxRelayCreator {
	return &creator{args: args}
}

// creator is the [flam.IOutboxRelayCreator] of the configurations of the
// [Driver] driver.
type creator struct {
	args creatorArgs
}

func (c *creator) Accept(
	bag flam.IBag,
) bool {
	return bag.String(factory.ConfigFieldDriver) == Driver
}

// Create returns the relay of the fields, failing at the first invalid
// one, over the database connection of its connection field and the
// broker of its broker field, taken from their factories, which keep
// owning them, after creating or updating its table unless its migrate
// field is false.
func (c *creator) Create(
	bag flam.IBag,
) (flam.IOutboxRelay, error) {
	id := bag.String(factory.ConfigFieldId)
	rd := &poller.Reader{Config: c.args.Config, Bag: bag}

	connection := rd.String(ConfigFieldConnection, DefaultConnectionConfigPath, defaultConnection, true)
	brokerId := rd.String(ConfigFieldBroker, DefaultBrokerConfigPath, defaultBroker, true)
	p := &process{
		id:         rd.String(ConfigFieldProcess, "", base.ProcessPrefix+id, true),
		relayId:    id,
		clock:      c.args.Clock,
		poll:       rd.Duration(ConfigFieldPoll, DefaultPollConfigPath, defaultPoll, true),
		batch:      rd.Int(ConfigFieldBatch, DefaultBatchConfigPath, defaultBatch, 1),
		lease:      rd.Duration(ConfigFieldLease, DefaultLeaseConfigPath, defaultLease, true),
		backoff:    rd.Duration(ConfigFieldBackoff, DefaultBackoffConfigPath, defaultBackoff, false),
		maxBackoff: rd.Duration(ConfigFieldMaxBackoff, DefaultMaxBackoffConfigPath, defaultMaxBackoff, false),
		delete:     rd.Bool(ConfigFieldDelete, DefaultDeleteConfigPath, defaultDelete),
		retention:  rd.Duration(ConfigFieldRetention, DefaultRetentionConfigPath, defaultRetention, false),
		cleanup:    rd.Duration(ConfigFieldCleanup, DefaultCleanupConfigPath, defaultCleanup, true),
	}
	stopTimeout := rd.Duration(ConfigFieldStopTimeout, DefaultStopTimeoutConfigPath, defaultStopTimeout, false)
	rd.Check(ConfigFieldMaxBackoff, p.maxBackoff >= p.backoff)
	migrateTable := rd.Bool(ConfigFieldMigrate, DefaultMigrateConfigPath, defaultMigrate)
	if rd.Invalid != "" {
		return nil, newErrInvalidField(base.CreateMessage, id, rd.Invalid)
	}
	p.poller = poller.New(c.args.Clock, c.args.Logger, outbox.LogChannel, stopTimeout)

	var err error
	if p.conn, err = c.connection(connection); err != nil {
		return nil, newErrConnection(base.CreateMessage, id, connection, err)
	}
	if p.broker, err = base.Broker(c.args.Brokers, brokerId); err != nil {
		return nil, base.NewErrBroker(base.CreateMessage, id, brokerId, err)
	}
	if migrateTable {
		if err := migrate(p.conn.Gorm()); err != nil {
			return nil, newErrMigrateRelay(base.CreateMessage, id, connection, err)
		}
	}
	return &relay{id: id, process: p}, nil
}

// connection returns the database connection of the id.
func (c *creator) connection(
	id string,
) (flam.IDatabaseConnection, error) {
	if c.args.Connections == nil {
		return nil, errNoConnectionFactory
	}
	return c.args.Connections.Get(id)
}
