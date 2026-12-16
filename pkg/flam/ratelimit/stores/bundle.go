package stores

import (
	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/bundle"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/database"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/memory"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/redis"
)

// NewBundle returns the [flam.IBundle] registering the bundles of every
// store driver, [memory.NewBundle], [redis.NewBundle] and
// [database.NewBundle], to be registered along with the bundle of
// [github.com/cjdias/flam-in-go/pkg/flam/ratelimit.NewBundle], which
// provides the [flam.IRateLimitStoreFactory]. Do not register any of the
// driver bundles along with this one, as a bundle id can only be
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
		QueueBundle(memory.NewBundle()).
		QueueBundle(redis.NewBundle()).
		QueueBundle(database.NewBundle()).
		Register()
}
