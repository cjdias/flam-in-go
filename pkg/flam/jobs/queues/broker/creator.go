package broker

import (
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/poller"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs/queues/internal/base"
)

// creatorArgs are the dependencies of the creator, taken from the
// container, the broker factory being optional so that the creator fails
// with an error telling the broker bundle is missing, and the logger
// optional so that the workers log nothing without one. The group tag
// repeats jobs.HandlerGroup, as a struct tag cannot use a constant.
type creatorArgs struct {
	dig.In

	Config   flam.IConfig
	Clock    flam.IClock
	Brokers  flam.IBrokerFactory `optional:"true"`
	Logger   flam.ILogger        `optional:"true"`
	Handlers []flam.IJobHandler  `group:"flam.jobs.handlers"`
}

// newCreator returns the [flam.IJobQueueCreator] of the broker queues,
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
// one, over the broker of its broker field, taken from the broker
// factory, which keeps owning it, and which must not broadcast.
func (c *creator) Create(
	bag flam.IBag,
) (flam.IJobQueue, error) {
	id := bag.String(factory.ConfigFieldId)
	r := &poller.Reader{Config: c.args.Config, Bag: bag}

	brokerId := r.String(ConfigFieldBroker, DefaultBrokerConfigPath, defaultBroker, true)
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
		concurrency: r.Int(ConfigFieldConcurrency, DefaultConcurrencyConfigPath, defaultConcurrency, 1),
		backoff:     r.Duration(ConfigFieldBackoff, DefaultBackoffConfigPath, defaultBackoff, false),
		maxBackoff:  r.Duration(ConfigFieldMaxBackoff, DefaultMaxBackoffConfigPath, defaultMaxBackoff, false),
	}
	w.deadTopic = r.String(ConfigFieldDeadTopic, "", q.topic+deadTopicSuffix, false)
	stopTimeout := r.Duration(ConfigFieldStopTimeout, DefaultStopTimeoutConfigPath, defaultStopTimeout, false)
	r.Check(ConfigFieldMaxBackoff, w.maxBackoff >= w.backoff)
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
	if q.broker, err = c.broker(brokerId); err != nil {
		return nil, newErrBroker(base.CreateMessage, id, brokerId, err)
	}
	if b, ok := q.broker.(flam.IBrokerBroadcaster); !ok || b.Broadcasts() {
		return nil, newErrBroadcast(base.CreateMessage, id, brokerId)
	}
	return q, nil
}

// broker returns the broker of the id.
func (c *creator) broker(
	id string,
) (flam.IBroker, error) {
	if c.args.Brokers == nil {
		return nil, errNoFactory
	}
	return c.args.Brokers.Get(id)
}
