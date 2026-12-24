package database

import (
	"strconv"
	"strings"

	"go.uber.org/dig"
	"gorm.io/plugin/dbresolver"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/poller"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs/queues/internal/base"
)

// creatorArgs are the dependencies of the creator, taken from the
// container, the connection and broker factories being optional so that
// the creator fails with an error telling which bundle is missing, and the
// logger optional so that the workers log nothing without one. The group
// tag repeats jobs.HandlerGroup, as a struct tag cannot use a constant.
type creatorArgs struct {
	dig.In

	Config      flam.IConfig
	Clock       flam.IClock
	Connections flam.IDatabaseConnectionFactory `optional:"true"`
	Brokers     flam.IBrokerFactory             `optional:"true"`
	Logger      flam.ILogger                    `optional:"true"`
	Handlers    []flam.IJobHandler              `group:"flam.jobs.handlers"`
}

// newCreator returns the [flam.IJobQueueCreator] of the database queues,
// reading the defaults of the missing fields from the configuration. It is
// the provider registered by the bundle returned from [NewBundle].
func newCreator(
	args creatorArgs,
) flam.IJobQueueCreator {
	return &creator{args: args}
}

// creator is the [flam.IJobQueueCreator] of the configurations of the
// [Driver] driver.
type creator struct {
	args creatorArgs
}

func (c *creator) Accept(
	bag flam.IBag,
) bool {
	return bag.String(factory.ConfigFieldDriver) == Driver
}

// Create returns the queue of the fields, failing at the first invalid
// one, over the database connection of its connection field, taken from
// the connection factory, which keeps owning it, after creating or
// updating its table unless its migrate field is false.
func (c *creator) Create(
	bag flam.IBag,
) (flam.IJobQueue, error) {
	id := bag.String(factory.ConfigFieldId)
	r := &poller.Reader{Config: c.args.Config, Bag: bag}

	connection := r.String(ConfigFieldConnection, DefaultConnectionConfigPath, defaultConnection, true)
	q := &queue{
		id:          id,
		clock:       c.args.Clock,
		topic:       r.String(ConfigFieldTopic, "", base.TopicPrefix+id, true),
		maxAttempts: r.Int(ConfigFieldMaxAttempts, DefaultMaxAttemptsConfigPath, defaultMaxAttempts, 1),
		logger:      c.args.Logger,
	}
	w := &worker{
		id:          r.String(ConfigFieldProcess, "", base.ProcessPrefix+id, true),
		queue:       q,
		poll:        r.Duration(ConfigFieldPoll, DefaultPollConfigPath, defaultPoll, true),
		concurrency: r.Int(ConfigFieldConcurrency, DefaultConcurrencyConfigPath, defaultConcurrency, 1),
		lease:       r.Duration(ConfigFieldLease, DefaultLeaseConfigPath, defaultLease, true),
		backoff:     r.Duration(ConfigFieldBackoff, DefaultBackoffConfigPath, defaultBackoff, false),
		maxBackoff:  r.Duration(ConfigFieldMaxBackoff, DefaultMaxBackoffConfigPath, defaultMaxBackoff, false),
		retention:   r.Duration(ConfigFieldRetention, DefaultRetentionConfigPath, defaultRetention, false),
		cleanup:     r.Duration(ConfigFieldCleanup, DefaultCleanupConfigPath, defaultCleanup, true),
		wakeCh:      make(chan struct{}, 1),
	}
	stopTimeout := r.Duration(ConfigFieldStopTimeout, DefaultStopTimeoutConfigPath, defaultStopTimeout, false)
	r.Check(ConfigFieldMaxBackoff, w.maxBackoff >= w.backoff)
	locking := r.OneOf(ConfigFieldLocking, DefaultLockingConfigPath, defaultLocking, LockingAuto, LockingSkipLocked, LockingNone)
	migrate := r.Bool(ConfigFieldMigrate, DefaultMigrateConfigPath, defaultMigrate)
	brokerId := r.String(ConfigFieldBroker, DefaultBrokerConfigPath, defaultBroker, false)
	if r.Invalid != "" {
		return nil, newErrInvalidField(base.CreateMessage, id, r.Invalid)
	}
	w.poller = poller.New(c.args.Clock, c.args.Logger, jobs.LogChannel, stopTimeout)
	q.worker = w

	handlers, herr := base.HandlersByKind(id, c.args.Handlers)
	if herr != nil {
		return nil, herr
	}
	w.handlers = handlers

	var err error
	if q.conn, err = c.connection(connection); err != nil {
		return nil, newErrConnection(base.CreateMessage, id, connection, err)
	}
	if brokerId != "" {
		if q.broker, err = c.broker(brokerId); err != nil {
			return nil, newErrBroker(base.CreateMessage, id, brokerId, err)
		}
	}
	if migrate {
		if err := q.conn.Clauses(dbresolver.Write).AutoMigrate(&Row{}); err != nil {
			return nil, newErrMigrateQueue(base.CreateMessage, id, connection, err)
		}
	}
	w.skipLocked = c.skipLocked(locking, q.conn)
	return q, nil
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

// broker returns the wakeup broker of the id.
func (c *creator) broker(
	id string,
) (flam.IBroker, error) {
	if c.args.Brokers == nil {
		return nil, errNoBrokerFactory
	}
	return c.args.Brokers.Get(id)
}

// skipLocked tells whether the worker of the locking claims with "FOR
// UPDATE SKIP LOCKED": always with LockingSkipLocked, never with
// LockingNone, and with LockingAuto on PostgreSQL, and on the MySQL
// servers supporting it, MySQL 8.0.1 or later and MariaDB 10.6 or later,
// as told by their version, read once from the write sources, the worker
// claiming without lock when it cannot be read.
func (c *creator) skipLocked(
	locking string,
	conn flam.IDatabaseConnection,
) bool {
	if locking != LockingAuto {
		return locking == LockingSkipLocked
	}
	switch conn.Gorm().Name() {
	case dialectPostgres:
		return true
	case dialectMySQL:
		var version string
		if err := conn.Clauses(dbresolver.Write).Raw("SELECT VERSION()").Scan(&version).Error; err != nil {
			return false
		}
		return mysqlSkipsLocked(version)
	}
	return false
}

// Names of the gorm dialects LockingAuto may claim with LockingSkipLocked
// on.
const (
	dialectPostgres = "postgres"
	dialectMySQL    = "mysql"
)

// mysqlSkipsLocked tells whether the MySQL server of the version, as
// returned by VERSION(), supports SKIP LOCKED: MySQL from 8.0.1, MariaDB,
// whose version holds "MariaDB", from 10.6.
func mysqlSkipsLocked(
	version string,
) bool {
	mariadb := strings.Contains(strings.ToLower(version), "mariadb")
	// the replication prefix MariaDB may answer the MySQL protocol with
	version = strings.TrimPrefix(version, "5.5.5-")
	end := strings.IndexFunc(version, func(r rune) bool { return r != '.' && (r < '0' || r > '9') })
	if end >= 0 {
		version = version[:end]
	}
	parts := [3]int{}
	for i, part := range strings.SplitN(version, ".", 3) {
		n, err := strconv.Atoi(part)
		if err != nil {
			return false
		}
		parts[i] = n
	}
	if mariadb {
		return parts[0] > 10 || (parts[0] == 10 && parts[1] >= 6)
	}
	return parts[0] > 8 || (parts[0] == 8 && (parts[1] > 0 || parts[2] >= 1))
}
