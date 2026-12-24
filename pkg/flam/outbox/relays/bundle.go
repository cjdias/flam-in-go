package relays

import (
	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/bundle"
	"github.com/cjdias/flam-in-go/pkg/flam/outbox/relays/database"
)

// NewBundle returns the [flam.IBundle] registering the bundles of every
// relay driver, [database.NewBundle], to be registered along with the
// bundle of [github.com/cjdias/flam-in-go/pkg/flam/outbox.NewBundle],
// which provides the [flam.IOutboxRelayFactory]. Do not register any of
// the driver bundles along with this one, as a bundle id can only be
// registered once.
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
		QueueBundle(database.NewBundle()).
		Register()
}
