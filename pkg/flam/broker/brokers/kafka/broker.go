package kafka

import (
	"context"
	"errors"
	"strconv"
	"time"

	kafkago "github.com/segmentio/kafka-go"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/broker"
	"github.com/cjdias/flam-in-go/pkg/flam/broker/brokers/internal/base"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/backoff"
)

// kafkaBroker is the [flam.IBroker] of the Kafka driver, owning its
// writer and the readers of its subscriptions.
type kafkaBroker struct {
	id           string
	client       flam.IBrokerKafkaClient
	writer       flam.IBrokerKafkaWriter
	reader       kafkago.ReaderConfig
	retryBackoff time.Duration
	// createAttempts is the number of writes of a message to a topic that
	// does not exist yet, while the cluster creates it, 1 when the topics
	// are not created on publish.
	createAttempts int
	registry       *base.Registry
	telemetry      *base.Telemetry
}

// compile time checks that *kafkaBroker implements IBroker and
// IBrokerBroadcaster
var (
	_ flam.IBroker            = (*kafkaBroker)(nil)
	_ flam.IBrokerBroadcaster = (*kafkaBroker)(nil)
)

func (b *kafkaBroker) Id() string {
	return b.id
}

// Broadcasts reports false, as the subscriptions of a consumer group,
// which every subscription joins, share the messages.
func (b *kafkaBroker) Broadcasts() bool {
	return false
}

// Publish writes the message on the topic, its [HeaderKey] header, if
// any, being its key, returning once its batch is written, as the
// acknowledgements of the broker require, or at once when asynchronous,
// traced and measured by the telemetry of the broker.
func (b *kafkaBroker) Publish(
	ctx context.Context,
	topic string,
	payload []byte,
	headers map[string]string,
) error {
	if err := b.registry.CheckPublish(brokerPublishMessage, topic); err != nil {
		return err
	}
	return b.telemetry.Publish(ctx, topic, headers, func(ctx context.Context, headers map[string]string) error {
		msg := kafkago.Message{Topic: topic, Value: payload}
		for name, value := range headers {
			if name == HeaderKey {
				msg.Key = []byte(value)
				continue
			}
			msg.Headers = append(msg.Headers, kafkago.Header{Key: name, Value: []byte(value)})
		}
		if err := b.write(ctx, msg); err != nil {
			return base.NewErrPublish(brokerPublishMessage, b.id, topic, err)
		}
		return nil
	})
}

// write writes the message, writing it again, after a backoff doubling
// from [topicBackoff] up to the retry backoff, while the topic is unknown
// and the broker creates the topics on publish, up to the create attempts,
// as the cluster answers the writes to a topic it is creating with
// [kafkago.UnknownTopicOrPartition] until its partitions have a leader.
func (b *kafkaBroker) write(
	ctx context.Context,
	msg kafkago.Message,
) error {
	err := b.writer.WriteMessages(ctx, msg)
	for attempt := 1; attempt < b.createAttempts && errors.Is(err, kafkago.UnknownTopicOrPartition); attempt++ {
		select {
		case <-ctx.Done():
			return errors.Join(err, context.Cause(ctx))
		case <-time.After(backoff.Delay(min(topicBackoff, b.retryBackoff), b.retryBackoff, attempt)):
		}
		err = b.writer.WriteMessages(ctx, msg)
	}
	return err
}

// Subscribe reads the topic with a reader of its own in the consumer group
// of the broker, which joins the group in the background, handling each
// message until its handler succeeds, waiting for the retry backoff
// between two attempts, then committing its offset.
func (b *kafkaBroker) Subscribe(
	ctx context.Context,
	topic string,
	handler flam.BrokerHandler,
) (flam.IBrokerSubscription, error) {
	if err := b.registry.CheckSubscribe(brokerSubscribeMessage, topic, handler); err != nil {
		return nil, err
	}
	sub := base.NewSubscription(ctx, topic)
	config := b.reader
	config.Topic = topic
	reader := b.client.Reader(config)
	run := func(ctx context.Context) error {
		return b.read(ctx, topic, reader, handler)
	}
	return b.registry.Start(brokerSubscribeMessage, sub, run, reader.Close)
}

// Close closes the subscriptions of the broker, then its writer, returning
// their errors joined.
func (b *kafkaBroker) Close() error {
	return errors.Join(b.registry.Close(), b.writer.Close())
}

// Messages of the errors of the broker.
const (
	brokerPublishMessage   = "unable to publish kafka broker message"
	brokerSubscribeMessage = "unable to subscribe to kafka broker topic"
	brokerReceiveMessage   = "unable to receive kafka broker message"
)

// read fetches the messages of the reader, handling each until its
// handler succeeds, then committing it, until the context is done, or a
// fetch or a commit fails.
func (b *kafkaBroker) read(
	ctx context.Context,
	topic string,
	reader flam.IBrokerKafkaReader,
	handler flam.BrokerHandler,
) error {
	for {
		m, err := reader.FetchMessage(ctx)
		if err != nil {
			return base.ReceiveErr(ctx, brokerReceiveMessage, b.id, topic, err)
		}
		msg := message(m)
		for b.telemetry.Handle(ctx, topic, handler, msg) != nil {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(b.retryBackoff):
			}
		}
		if err := commit(ctx, reader, m); err != nil {
			return base.ReceiveErr(ctx, brokerReceiveMessage, b.id, topic, err)
		}
	}
}

// commitTimeout bounds the commit of a message handled.
const commitTimeout = 5 * time.Second

// commit commits the offset of the message within commitTimeout, even
// when the context is done, as when the subscription ends while its
// handler runs, so that a message handled is not delivered again.
func commit(
	ctx context.Context,
	reader flam.IBrokerKafkaReader,
	m kafkago.Message,
) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), commitTimeout)
	defer cancel()
	return reader.CommitMessages(ctx, m)
}

// message returns the message of the Kafka message, its id being its
// partition and offset, such as "0:42", and its key, if any, its
// [HeaderKey] header.
func message(
	m kafkago.Message,
) flam.IBrokerMessage {
	headers := make(map[string]string, len(m.Headers)+1)
	for _, header := range m.Headers {
		headers[header.Key] = string(header.Value)
	}
	if len(m.Key) > 0 {
		headers[HeaderKey] = string(m.Key)
	}
	id := strconv.Itoa(m.Partition) + ":" + strconv.FormatInt(m.Offset, 10)
	return broker.NewMessage(id, m.Topic, m.Value, headers)
}
