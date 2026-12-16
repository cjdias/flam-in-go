package recovery

import (
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/bundle"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/grpc"
)

// NewBundle returns the [flam.IBundle] of the recovery interceptor driver,
// providing its [flam.IGrpcInterceptorCreator] in the
// [grpc.InterceptorCreatorGroup] group. It is also a
// [flam.IConfigurableBundle], configuring by default an interceptor of id
// [Id] with this driver, setting the defaults of the interceptor fields,
// and setting the default list of the interceptors of the servers, at
// [grpc.DefaultInterceptorsConfigPath], to [Id] alone, so that a panic of
// a handler does not end the process of a server that lists no
// interceptor. A server listing its interceptors, or an application
// setting that default list, should list [Id] among them.
//
// The creator takes the [flam.ILogger] from the container when provided:
// register the log bundle to create recovery interceptors.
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
		grpc.InterceptorConfigPath + "." + Id: container.Bag{factory.ConfigFieldDriver: Driver},
		grpc.DefaultInterceptorsConfigPath:    []any{Id},
		DefaultChannelConfigPath:              defaultChannel,
		DefaultLevelConfigPath:                defaultLevel.String(),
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
		QueueProvider(newCreator, dig.Group(grpc.InterceptorCreatorGroup)).
		Register()
}
