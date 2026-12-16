package ratelimit

import (
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/bundle"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
)

// NewBundle returns the [flam.IBundle] of the ratelimit middleware driver,
// providing its [flam.IRestMiddlewareCreator] in the
// [rest.MiddlewareCreatorGroup] group. It is also a
// [flam.IConfigurableBundle], configuring by default a middleware of id
// [Id] with this driver, and setting the defaults of the middleware
// fields: list [Id] among the middlewares of a server to use it, after the
// middlewares setting the principal, so that it limits each principal
// rather than each IP.
//
// The creator takes the [flam.IRateLimitStoreFactory] from the
// container: register the bundles of
// [github.com/cjdias/flam-in-go/pkg/flam/ratelimit] and
// [github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores], the latter
// configuring the "memory" store, the default one of the middlewares.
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
		rest.MiddlewareConfigPath + "." + Id: container.Bag{factory.ConfigFieldDriver: Driver},
		DefaultRateConfigPath:                defaultRate,
		DefaultBurstConfigPath:               defaultBurst,
		DefaultStoreConfigPath:               defaultStore,
		DefaultFailOpenConfigPath:            defaultFailOpen,
		DefaultTrustedProxyHeaderConfigPath:  defaultTrustedProxyHeader,
		DefaultIPv6PrefixConfigPath:          defaultIPv6Prefix,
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
		QueueProvider(newCreator, dig.Group(rest.MiddlewareCreatorGroup)).
		Register()
}
