package memory

import (
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/bundle"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
)

// NewBundle returns the [flam.IBundle] of the memory store driver,
// providing its [flam.IRateLimitStoreCreator] in the
// [ratelimit.StoreCreatorGroup] group. Its stores read the time from the
// [flam.IClock] of the bundle of
// [github.com/cjdias/flam-in-go/pkg/flam/clock], to register along with
// it. It is also a [flam.IConfigurableBundle], configuring by default a
// store of id [Id] with this driver, the default store of the ratelimit
// REST middleware, and setting the defaults of the store fields.
func NewBundle() flam.IBundle {
	return &bundleImpl{}
}

// bundleImpl is the [flam.IBundle] returned by [NewBundle].
type bundleImpl struct{}

// compile time check that *bundleImpl implements IConfigurableBundle
var _ flam.IConfigurableBundle = (*bundleImpl)(nil)

func (b *bundleImpl) Id() string {
	return bundleId
}

func (b *bundleImpl) Config(
	bag flam.IBag,
) error {
	for path, value := range map[string]any{
		ratelimit.StoreConfigPath + "." + Id: container.Bag{factory.ConfigFieldDriver: Driver},
		DefaultMaxKeysConfigPath:             defaultMaxKeys,
	} {
		if err := bag.Set(path, value); err != nil {
			return err
		}
	}
	return nil
}

func (b *bundleImpl) Register(
	app flam.IApp,
) error {
	return bundle.NewRegisterer(app).
		QueueProvider(newCreator, dig.Group(ratelimit.StoreCreatorGroup)).
		Register()
}
