package outbox

import (
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// relayFactoryArgs are the dependencies of the relay factory, taken from
// the container. The group tag repeats RelayCreatorGroup, as a struct tag
// cannot use a constant.
type relayFactoryArgs struct {
	dig.In

	Config   flam.IConfig
	Creators []flam.IOutboxRelayCreator `group:"flam.outbox.relays.creator"`
}

// newRelayFactory returns the relay factory creating the relays
// configured at RelayConfigPath with the creators of the
// RelayCreatorGroup group.
func newRelayFactory(
	args relayFactoryArgs,
) (flam.IOutboxRelayFactory, error) {
	return factory.New(args.Config.Bag(RelayConfigPath), args.Creators...)
}
