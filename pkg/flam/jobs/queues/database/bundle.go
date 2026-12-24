package database

import (
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/bundle"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs"
)

// NewBundle returns the [flam.IBundle] of the database queue driver,
// providing its [flam.IJobQueueCreator] in the [jobs.QueueCreatorGroup]
// group. Its queues take their connections from the
// [flam.IDatabaseConnectionFactory] of the bundle of
// [github.com/cjdias/flam-in-go/pkg/flam/database], their wakeup brokers,
// when configured, from the [flam.IBrokerFactory] of the bundle of
// [github.com/cjdias/flam-in-go/pkg/flam/broker], and read the time from
// the [flam.IClock] of the bundle of
// [github.com/cjdias/flam-in-go/pkg/flam/clock], to register along with
// them. It configures no queue.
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
		QueueProvider(newCreator, dig.Group(jobs.QueueCreatorGroup)).
		Register()
}
