package outbox

import (
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/bundle"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// NewBundle returns the [flam.IBundle] of the outbox feature, providing to
// the application container:
//   - a single [flam.IOutboxRelayFactory], created on first use from the
//     configuration at [RelayConfigPath] and the creators of the
//     [RelayCreatorGroup] group, reading the configuration once;
//   - the process of every configured relay, in the
//     [watchdog.ProcessGroup] group, so that the kennel of
//     [github.com/cjdias/flam-in-go/pkg/flam/watchdog] runs them, as
//     configured at [watchdog.ProcessConfigPath] by their process id.
//
// It provides no relay driver: register them with the bundle of
// [github.com/cjdias/flam-in-go/pkg/flam/outbox/relays], along with the
// bundles of what the drivers use, as their documentation tells, and the
// bundles of the clock and of the watchdog.
//
// The bundle also implements [flam.IClosableBundle]: closing the
// application closes the relay factory, and so its relays, stopping their
// processes. As the factory is taken from the container, closing an
// application that never used it creates it first, and fails when it
// cannot be created. As the bundles close in the reverse order of their
// registration, register the bundles of what the relays use, such as the
// database and broker bundles, before this one.
func NewBundle() flam.IBundle {
	return &bundleImpl{}
}

// bundleImpl is the [flam.IBundle] returned by [NewBundle].
type bundleImpl struct{}

// compile time check that *bundleImpl implements IClosableBundle
var _ flam.IClosableBundle = (*bundleImpl)(nil)

func (b *bundleImpl) Id() string {
	return bundleId
}

func (b *bundleImpl) Register(
	app flam.IApp,
) error {
	return bundle.NewRegisterer(app).
		QueueProvider(newRelayFactory).
		QueueProvider(b.provideProcesses, dig.Group(watchdog.ProcessGroup+",flatten")).
		Register()
}

func (b *bundleImpl) Close(
	app flam.IApp,
) error {
	return app.Invoke(b.closeRelayFactory)
}

// provideProcesses provides the processes of the configured relays, in id
// order, failing with the error of the first relay that cannot be
// created.
func (b *bundleImpl) provideProcesses(
	relays flam.IOutboxRelayFactory,
) ([]flam.IWatchdogProcess, error) {
	ids := relays.Available()
	processes := make([]flam.IWatchdogProcess, 0, len(ids))
	for _, id := range ids {
		r, err := relays.Get(id)
		if err != nil {
			return nil, err
		}
		processes = append(processes, r.Process())
	}
	return processes, nil
}

func (b *bundleImpl) closeRelayFactory(
	f flam.IOutboxRelayFactory,
) error {
	return f.Close()
}
