# broker examples

The broker feature provides the broker factory: a broker publishes opaque
payloads, with string headers, on topics, and subscribes handlers to them,
across processes. The drivers are `redis` (Pub/Sub, at most once to every
subscription, or Streams, at least once to one subscription of each
consumer group), `nats` (core NATS, at most once, broadcast or queue group,
or JetStream, at least once) and `kafka` (at least once, consumer groups).
`PublishJSON` and `SubscribeJSON` carry typed values, and `NewProcess` runs
a subscription as a process of the kennel.

| Folder | What it shows | Needs |
|---|---|---|
| [pubsub](pubsub) | redis Pub/Sub over a mini connection: Publish and Subscribe, headers, broadcast to every subscription, closing a subscription, PublishJSON and SubscribeJSON dropping undecodable payloads, at most once delivery, ErrInvalidTopic | nothing |
| [streams](streams) | redis Streams over a mini connection: consumer groups sharing or each receiving the messages, message ids, start of a new group, a failed message delivered again after claim_idle, ending a subscription with its context | nothing |
| [process](process) | `broker.NewProcess` as a process of the kennel, with its clock, logger and backoff options, stopped by closing the kennel | nothing |
| [nats](nats) | core NATS broadcast, wildcard subjects and queue groups, then JetStream with a stream, a durable consumer and a failed message delivered again | a NATS server with JetStream, at `FLAM_EXAMPLE_NATS_URL` |
| [kafka](kafka) | Kafka consumer groups, a topic created by its first publication, message keys and partitions, offsets as ids, a failed message handled again before the next ones | a Kafka cluster, at `FLAM_EXAMPLE_KAFKA_BROKERS` |

Run them from the root of the repository:

```
go run ./examples/broker/pubsub
go run ./examples/broker/streams
go run ./examples/broker/process
FLAM_EXAMPLE_NATS_URL=nats://127.0.0.1:4222 go run ./examples/broker/nats
FLAM_EXAMPLE_KAFKA_BROKERS=127.0.0.1:9092 go run ./examples/broker/kafka
```

Without their environment variable, the nats and kafka examples print how
to run them and exit successfully.
