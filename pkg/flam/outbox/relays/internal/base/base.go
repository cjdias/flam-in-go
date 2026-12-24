package base

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// Prepare checks the message of the topic, added with a transaction that
// is nil when nilTx holds, and returns its payload, empty rather than nil,
// and the JSON encoding of its headers, "" for none, failing with the
// error wrapping outbox.ErrNilTx or outbox.ErrInvalidTopic.
func Prepare(
	nilTx bool,
	topic string,
	payload []byte,
	headers map[string]string,
) ([]byte, string, *flam.Error) {
	switch {
	case nilTx:
		return nil, "", newErrNilTx(AddMessage, topic)
	case topic == "":
		return nil, "", newErrInvalidTopic(AddMessage, topic)
	}
	if payload == nil {
		payload = []byte{}
	}
	if len(headers) == 0 {
		return payload, "", nil
	}
	encoded, _ := json.Marshal(headers) // a map of strings always encodes
	return payload, string(encoded), nil
}

// Encode returns the JSON encoding of the value of a message of the
// topic, failing with the error wrapping outbox.ErrEncode.
func Encode(
	topic string,
	value any,
) ([]byte, *flam.Error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return nil, newErrEncode(AddMessage, topic, err)
	}
	return payload, nil
}

// Broker returns the broker of the id from the factory, failing when the
// container provides none.
func Broker(
	brokers flam.IBrokerFactory,
	id string,
) (flam.IBroker, error) {
	if brokers == nil {
		return nil, errNoBrokerFactory
	}
	return brokers.Get(id)
}

// Publish publishes with the broker the message of the id and topic,
// whose headers are their JSON encoding, or "" for none, for the relay of
// the id, failing with the error wrapping outbox.ErrDecode when the
// headers cannot be decoded, or outbox.ErrPublish when the broker refuses
// the message.
func Publish(
	ctx context.Context,
	broker flam.IBroker,
	id string,
	message any,
	topic string,
	payload []byte,
	headers string,
) *flam.Error {
	var decoded map[string]string
	if headers != "" {
		if err := json.Unmarshal([]byte(headers), &decoded); err != nil {
			return newErrDecode(PublishMessage, id, message, topic, err)
		}
	}
	if err := broker.Publish(ctx, topic, payload, decoded); err != nil {
		return newErrPublish(PublishMessage, id, message, topic, broker.Id(), err)
	}
	return nil
}

// errNoBrokerFactory is the cause of the outbox.ErrBroker errors when the
// container provides no broker factory.
var errNoBrokerFactory = errors.New("no broker factory, register the broker bundle")
