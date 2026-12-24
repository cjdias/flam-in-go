package outbox

import (
	"errors"
)

// The errors shared by the outbox drivers, wrapped by the errors their
// functions return and their relays log, each driver adding its own.
var (
	// ErrNilTx is the error wrapped by the error returned from the Add
	// functions of the drivers when the transaction is nil.
	ErrNilTx = errors.New("nil outbox transaction")

	// ErrInvalidTopic is the error wrapped by the error returned from the
	// Add functions of the drivers when the topic is empty.
	ErrInvalidTopic = errors.New("invalid outbox topic")

	// ErrEncode is the error wrapped, along with the error of the encoder,
	// by the error returned from the AddJSON functions of the drivers when
	// the value cannot be encoded.
	ErrEncode = errors.New("unable to encode outbox message")

	// ErrAdd is the error wrapped, along with the error of the store, by
	// the error returned from the Add functions of the drivers when the
	// message cannot be stored.
	ErrAdd = errors.New("unable to add outbox message")

	// ErrBroker is the error wrapped, along with the error of the
	// [flam.IBrokerFactory], by the error of the creation of a relay when
	// its broker cannot be taken from the factory, or when the container
	// provides no factory.
	ErrBroker = errors.New("unable to get outbox relay broker")

	// ErrRunning is the error wrapped by the error returned from the Run
	// method of the process of a relay when it runs already.
	ErrRunning = errors.New("outbox relay running")

	// ErrDecode is the error wrapped, along with the error of the decoder,
	// by the error a relay logs when the headers of a message cannot be
	// decoded, the message being retried as when the broker refuses it.
	ErrDecode = errors.New("unable to decode outbox message headers")

	// ErrPublish is the error wrapped, along with the error of the broker,
	// by the error a relay logs when the broker refuses a message, which
	// is retried after a backoff.
	ErrPublish = errors.New("unable to publish outbox message")
)
