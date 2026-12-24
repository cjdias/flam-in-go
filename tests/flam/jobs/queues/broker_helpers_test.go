package queues

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	flambroker "github.com/cjdias/flam-in-go/pkg/flam/broker"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs/queues/broker"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// memDriver is the driver of the brokers of memCreator.
const memDriver = "test.memory"

// Fields of the configuration of a memBroker.
const (
	memFieldBroadcasts = "broadcasts" // the broker broadcasts
	memFieldSilent     = "silent"     // the broker cannot tell whether it broadcasts
)

// envelope is the JSON message of a job of a broker queue.
type envelope struct {
	Id          string          `json:"id"`
	Kind        string          `json:"kind"`
	Payload     json.RawMessage `json:"payload"`
	Attempt     int             `json:"attempt"`
	MaxAttempts int             `json:"max_attempts"`
	EnqueuedAt  time.Time       `json:"enqueued_at"`
	LastError   string          `json:"last_error,omitempty"`
}

// memBroker is a flam.IBroker keeping the messages of each topic in
// memory, delivering each to one subscription, and delivering again the
// messages whose handler failed: at once to the same subscription first
// when again is set, as a backend may before the subscription closes,
// then to any subscription.
type memBroker struct {
	id         string
	broadcasts bool
	again      atomic.Bool

	mu           sync.Mutex
	topics       map[string]chan flam.IBrokerMessage
	published    []flam.IBrokerMessage
	failPublish  func(topic string) error
	subscribeErr error

	subscriptions atomic.Int64 // the subscriptions running
	redelivered   atomic.Int64 // the messages delivered again
}

func (b *memBroker) Id() string { return b.id }

func (b *memBroker) Close() error { return nil }

func (b *memBroker) Broadcasts() bool { return b.broadcasts }

func (b *memBroker) Publish(_ context.Context, topic string, payload []byte, headers map[string]string) error {
	b.mu.Lock()
	fail := b.failPublish
	b.mu.Unlock()
	if fail != nil {
		if err := fail(topic); err != nil {
			return err
		}
	}
	msg := flambroker.NewMessage("", topic, payload, headers)
	b.mu.Lock()
	b.published = append(b.published, msg)
	b.mu.Unlock()
	b.topic(topic) <- msg
	return nil
}

func (b *memBroker) Subscribe(ctx context.Context, topic string, handler flam.BrokerHandler) (flam.IBrokerSubscription, error) {
	b.mu.Lock()
	err := b.subscribeErr
	b.mu.Unlock()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	s := &memSubscription{topic: topic, cancel: cancel, done: make(chan struct{})}
	ch := b.topic(topic)
	b.subscriptions.Add(1)
	go func() {
		defer close(s.done)
		defer b.subscriptions.Add(-1)
		for {
			select {
			case <-ctx.Done():
				return
			case msg := <-ch:
				if handler(ctx, msg) == nil {
					continue
				}
				b.redelivered.Add(1)
				if b.again.Load() {
					if handler(ctx, msg) == nil {
						continue
					}
					b.redelivered.Add(1)
				}
				ch <- msg
			}
		}
	}()
	return s, nil
}

// setFailPublish makes Publish fail with the error fail returns for the
// topic, if any, nil publishing every message.
func (b *memBroker) setFailPublish(fail func(topic string) error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failPublish = fail
}

// setSubscribeErr makes Subscribe fail with the error, nil subscribing.
func (b *memBroker) setSubscribeErr(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.subscribeErr = err
}

// envelopes returns the envelopes published on the topic, in order.
func (b *memBroker) envelopes(t *testing.T, topic string) []envelope {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	list := []envelope{}
	for _, msg := range b.published {
		if msg.Topic() == topic {
			var env envelope
			testutil.NoError(t, json.Unmarshal(msg.Payload(), &env))
			list = append(list, env)
		}
	}
	return list
}

// topic returns the channel of the messages of the topic.
func (b *memBroker) topic(topic string) chan flam.IBrokerMessage {
	b.mu.Lock()
	defer b.mu.Unlock()
	ch, ok := b.topics[topic]
	if !ok {
		ch = make(chan flam.IBrokerMessage, 100)
		b.topics[topic] = ch
	}
	return ch
}

// memSubscription is the flam.IBrokerSubscription of a memBroker.
type memSubscription struct {
	topic  string
	cancel context.CancelFunc
	done   chan struct{}
}

func (s *memSubscription) Topic() string { return s.topic }

func (s *memSubscription) Done() <-chan struct{} { return s.done }

func (s *memSubscription) Err() error { return nil }

func (s *memSubscription) Close() error {
	s.cancel()
	<-s.done
	return nil
}

// silentBroker is a flam.IBroker that cannot tell whether it broadcasts.
type silentBroker struct {
	flam.IBroker
}

// memCreator is the flam.IBrokerCreator of the memBroker values, keeping
// them by id for the tests to reach.
type memCreator struct {
	mu      sync.Mutex
	brokers map[string]*memBroker
}

func (c *memCreator) Accept(bag flam.IBag) bool {
	return bag.String(factory.ConfigFieldDriver) == memDriver
}

func (c *memCreator) Create(bag flam.IBag) (flam.IBroker, error) {
	b := &memBroker{
		id:         bag.String(factory.ConfigFieldId),
		broadcasts: bag.Bool(memFieldBroadcasts),
		topics:     map[string]chan flam.IBrokerMessage{},
	}
	c.mu.Lock()
	c.brokers[b.id] = b
	c.mu.Unlock()
	if bag.Bool(memFieldSilent) {
		return silentBroker{IBroker: b}, nil
	}
	return b, nil
}

// brokerEnv is an env whose queue "main" is of the broker driver, over the
// memBroker "mem".
type brokerEnv struct {
	*env

	creator *memCreator
}

// brokerOptions are the options of newBrokerEnv.
type brokerOptions struct {
	queue    container.Bag // the fields of the queue "main", over the defaults of the driver
	mem      container.Bag // the fields of the broker "mem"
	handlers []flam.IJobHandler
	values   map[string]any
	noLogger bool
}

// newBrokerEnv returns the brokerEnv of the options.
func newBrokerEnv(t *testing.T, o brokerOptions) *brokerEnv {
	t.Helper()
	queue := container.Bag{factory.ConfigFieldDriver: broker.Driver, broker.ConfigFieldBroker: "mem"}
	for field, value := range o.queue {
		queue[field] = value
	}
	mem := container.Bag{factory.ConfigFieldDriver: memDriver}
	for field, value := range o.mem {
		mem[field] = value
	}
	values := map[string]any{flambroker.BrokerConfigPath + ".mem": mem}
	for path, value := range o.values {
		values[path] = value
	}
	creator := &memCreator{brokers: map[string]*memBroker{}}
	e := newEnv(t, options{
		queue:    queue,
		values:   values,
		handlers: o.handlers,
		noLogger: o.noLogger,
		setups: []func(a *testutil.App){func(a *testutil.App) {
			testutil.NoError(t, a.Provide(func() flam.IBrokerCreator { return creator }, dig.Group(flambroker.BrokerCreatorGroup)))
		}},
	})
	return &brokerEnv{env: e, creator: creator}
}

// mem returns the memBroker "mem", creating it.
func (e *brokerEnv) mem(t *testing.T) *memBroker {
	t.Helper()
	_, err := e.brokers(t).Get("mem")
	testutil.NoError(t, err)
	e.creator.mu.Lock()
	defer e.creator.mu.Unlock()
	return e.creator.brokers["mem"]
}

// logged returns the condition of an entry whose message holds the text.
func (e *brokerEnv) logged(text string) func() bool {
	return func() bool {
		_, ok := e.logger.find(text)
		return ok
	}
}
