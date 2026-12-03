package config

import (
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/periodic"
)

// reloaderArgs are the dependencies of the reloader, taken from the
// container. The trigger factory is optional, as it is only required while
// the period is positive.
type reloaderArgs struct {
	dig.In

	Config   flam.IConfig
	Triggers flam.ITriggerFactory `optional:"true"`
}

// newReloader returns the reloader reloading the sources of the
// configuration with a trigger of the factory, which may be nil when no
// trigger factory is provided. It is a provider registered by the bundle
// returned from [NewBundle].
func newReloader(
	args reloaderArgs,
) *reloader {
	return &reloader{
		trigger: periodic.New(args.Config, args.Triggers, periodic.Options{
			ID:             ReloaderTriggerID,
			Path:           ReloadPeriodConfigPath,
			Default:        defaultReloadPeriod,
			BootMessage:    reloaderBootMessage,
			ObserveMessage: reloaderObserveMessage,
			Callback:       args.Config.ReloadSources,
			Wrap:           newErrWrapped,
			MissingFactory: newErrMissingTriggerFactory,
		}),
	}
}

// reloader reloads the sources of the configuration, with its
// ReloadSources method, at the period stored at [ReloadPeriodConfigPath],
// with a recurring trigger of id [ReloaderTriggerID] restarted when the
// period changes. A failure to restart the trigger when the period
// changes, which leaves no trigger running, is dropped, as nobody waits
// for an observer.
type reloader struct {
	trigger *periodic.Trigger
}

// Boot observes the period, with an observer of id [ReloaderTriggerID],
// then starts the trigger when the period is positive. It fails with the
// error of AddObserver, ErrMissingTriggerFactory when the period is
// positive and no trigger factory is provided, or the error of the
// trigger creation, in which case it removes the observer.
func (r *reloader) Boot() error {
	return r.trigger.Boot()
}

// Close stops the trigger and removes the observer of the period added by
// Boot, after which a change of the period starts nothing. It returns the
// error of the trigger Close. Closing a reloader never booted, or closed
// already, does nothing more.
func (r *reloader) Close() error {
	return r.trigger.Close()
}

// Messages of the errors returned by the reloader.
const (
	reloaderBootMessage    = "unable to boot config reloader"
	reloaderObserveMessage = "unable to restart config reloader"
)
