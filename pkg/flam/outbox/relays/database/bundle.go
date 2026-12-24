package database

import (
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/bundle"
	"github.com/cjdias/flam-in-go/pkg/flam/outbox"
)

// NewBundle returns the [flam.IBundle] of the database relay driver,
// providing its [flam.IOutboxRelayCreator] in the
// [outbox.RelayCreatorGroup] group. Its relays take their connections from
// the [flam.IDatabaseConnectionFactory] of the bundle of
// [github.com/cjdias/flam-in-go/pkg/flam/database], their brokers from the
// [flam.IBrokerFactory] of the bundle of
// [github.com/cjdias/flam-in-go/pkg/flam/broker], and read the time from
// the [flam.IClock] of the bundle of
// [github.com/cjdias/flam-in-go/pkg/flam/clock], to register along with
// them. It configures no relay.
func NewBundle() flam.IBundle {
	return &bundleImpl{}
}

// bundleImpl is the [flam.IBundle] returned by [NewBundle].
type bundleImpl struct{}

// compile time check that *bundleImpl implements IBundle
var _ flam.IBundle = (*bundleImpl)(nil)

func (b *bundleImpl) Id() string {
	return bundleId
}

func (b *bundleImpl) Register(
	app flam.IApp,
) error {
	return bundle.NewRegisterer(app).
		QueueProvider(newCreator, dig.Group(outbox.RelayCreatorGroup)).
		Register()
}
