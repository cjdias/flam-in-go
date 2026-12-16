package redis

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/broker/brokers/internal/base"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// creatorArgs are the dependencies of the creator, taken from the
// container, the connection factory being optional so that the other
// drivers work without the redis bundle.
type creatorArgs struct {
	dig.In

	Config      flam.IConfig
	Connections flam.IRedisConnectionFactory `optional:"true"`
	Telemetry   base.TelemetryArgs
}

// newCreator returns the [flam.IBrokerCreator] of the redis brokers,
// reading the defaults of the missing fields from the configuration. It is
// the provider registered by the bundle returned from [NewBundle].
func newCreator(
	args creatorArgs,
) flam.IBrokerCreator {
	return &creator{config: args.Config, connections: args.Connections, telemetry: args.Telemetry}
}

// creator is the [flam.IBrokerCreator] of the configurations with the
// [Driver] driver.
type creator struct {
	config      flam.IConfig
	connections flam.IRedisConnectionFactory
	telemetry   base.TelemetryArgs
}

func (c *creator) Accept(
	bag flam.IBag,
) bool {
	return bag.String(factory.ConfigFieldDriver) == Driver
}

// Create returns the broker of the fields, failing at the first invalid
// one, over the redis connection of its connection field, taken from the
// connection factory, which keeps owning it.
func (c *creator) Create(
	bag flam.IBag,
) (flam.IBroker, error) {
	id := bag.String(factory.ConfigFieldId)
	r := base.NewReader(c.config, bag)

	connection := r.String(ConfigFieldConnection, DefaultConnectionConfigPath, defaultConnection, true)
	b := &redisBroker{
		id:        id,
		mode:      r.OneOf(ConfigFieldMode, DefaultModeConfigPath, defaultMode, ModePubSub, ModeStreams),
		group:     r.String(ConfigFieldGroup, "", "", false),
		consumer:  r.String(ConfigFieldConsumer, "", "", false),
		start:     r.OneOf(ConfigFieldStart, DefaultStartConfigPath, defaultStart, StartNew, StartAll),
		batch:     int64(r.Int(ConfigFieldBatch, DefaultBatchConfigPath, defaultBatch, 1)),
		block:     r.Duration(ConfigFieldBlock, DefaultBlockConfigPath, defaultBlock),
		claimIdle: r.Duration(ConfigFieldClaimIdle, DefaultClaimIdleConfigPath, defaultClaimIdle),
		maxLen:    int64(r.Int(ConfigFieldMaxLen, DefaultMaxLenConfigPath, defaultMaxLen, 0)),
		registry:  base.NewRegistry(id),
	}
	r.Check(ConfigFieldBlock, b.block > 0) // a zero block waits forever
	telemetry := r.Telemetry()
	if field := r.Invalid(); field != "" {
		return nil, newErrInvalidField(creatorCreateMessage, id, field)
	}
	var err error
	if b.telemetry, err = base.NewTelemetry(c.telemetry, telemetry, id, messagingSystem); err != nil {
		return nil, base.NewErrRegister(creatorCreateMessage, id, err)
	}
	if b.group == "" {
		b.group = id
	}

	if c.connections == nil {
		err = errNoFactory
	} else {
		b.conn, err = c.connections.Get(connection)
	}
	if err != nil {
		return nil, newErrConnection(creatorCreateMessage, id, connection, err)
	}
	return b, nil
}

// creatorCreateMessage is the message of the errors returned by Create.
const creatorCreateMessage = "unable to create redis broker"

// errNoFactory is the cause of the ErrConnection errors when the container
// provides no connection factory.
var errNoFactory = errors.New("no redis connection factory, register the redis bundle")

// consumers numbers the consumers named by the brokers, unique to each
// subscription of the process.
var consumers atomic.Uint64

// consumerName returns the name of a consumer unique to a subscription,
// made of the broker id, the process id and a number.
func consumerName(
	id string,
) string {
	return fmt.Sprintf("%s-%d-%d", id, os.Getpid(), consumers.Add(1))
}

// isConsumerName tells whether the name is one consumerName gives for the
// id: the id, the process id and a number, separated by dashes.
func isConsumerName(
	id string,
	name string,
) bool {
	rest, ok := strings.CutPrefix(name, id+"-")
	if !ok {
		return false
	}
	pid, number, ok := strings.Cut(rest, "-")
	return ok && isDigits(pid) && isDigits(number)
}

// isDigits tells whether the string is made of decimal digits only, and
// not empty.
func isDigits(
	s string,
) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
