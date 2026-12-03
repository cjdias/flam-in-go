package rotatingfile

import (
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/bundle"
	"github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/streams/internal/base"
)

// NewBundle returns the [flam.IBundle] of the rotating file stream driver,
// providing its [flam.ILogStreamCreator] in the [log.StreamCreatorGroup]
// group. It is also a [flam.IConfigurableBundle], setting the defaults of
// the stream fields at [DefaultLevelConfigPath],
// [DefaultSerializerConfigPath], [DefaultDiskConfigPath],
// [DefaultModeConfigPath] and [DefaultMaxFilesConfigPath]. It configures
// no stream, as a stream needs a path.
//
// The creator takes the [flam.ILogSerializerFactory] and the [flam.IClock]
// from the container, and the [flam.IDiskFactory] when provided: register
// the log, clock and disk bundles to create rotating file streams.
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
		DefaultLevelConfigPath:      defaultLevel.String(),
		DefaultSerializerConfigPath: defaultSerializer,
		DefaultDiskConfigPath:       defaultDisk,
		DefaultModeConfigPath:       base.ModeString(defaultMode),
		DefaultMaxFilesConfigPath:   defaultMaxFiles,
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
		QueueProvider(newCreator, dig.Group(log.StreamCreatorGroup)).
		Register()
}
