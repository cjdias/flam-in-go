package log

import (
	"errors"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/periodic"
)

// flusherArgs are the dependencies of the flusher, taken from the
// container. The trigger factory is optional, as it is only required while
// the period is positive.
type flusherArgs struct {
	dig.In

	Config   flam.IConfig
	Logger   flam.ILogger
	Triggers flam.ITriggerFactory `optional:"true"`
}

// newFlusher returns the flusher flushing the logger with a trigger of the
// factory, which may be nil when no trigger factory is provided. It is a
// provider registered by the bundle returned from [NewBundle].
func newFlusher(
	args flusherArgs,
) *flusher {
	f := &flusher{logger: args.Logger}
	f.trigger = periodic.New(args.Config, args.Triggers, periodic.Options{
		ID:             FlusherTriggerID,
		Path:           FlusherPeriodConfigPath,
		Default:        defaultFlushPeriod,
		BootMessage:    flusherBootMessage,
		ObserveMessage: flusherObserveMessage,
		Callback:       f.flush,
		OnError:        f.onError,
		OnObserveError: f.onObserveError,
		Wrap:           newErrFlusher,
		MissingFactory: newErrMissingTriggerFactory,
	})
	return f
}

// flusher flushes the logger at the period stored at
// [FlusherPeriodConfigPath], with a recurring trigger of id
// [FlusherTriggerID] restarted when the period changes.
type flusher struct {
	logger  flam.ILogger
	trigger *periodic.Trigger
}

// Boot observes the period, with an observer of id [FlusherTriggerID],
// then starts the trigger when the period is positive. It fails with the
// error of AddObserver, ErrMissingTriggerFactory when the period is
// positive and no trigger factory is provided, or the error of the
// trigger creation, in which case it removes the observer.
func (f *flusher) Boot() error {
	return f.trigger.Boot()
}

// Close stops the trigger and removes the observer of the period added by
// Boot, after which a change of the period starts nothing, then flushes
// the logger a last time, so that no entry is lost. It returns the errors
// of the trigger Close and of the flush, joined. Closing a flusher closed
// already only flushes the logger.
func (f *flusher) Close() error {
	errs := []error{f.trigger.Close()}
	if err := f.logger.Flush(); err != nil {
		errs = append(errs, newErrFlusher(flusherCloseMessage, err))
	}
	return errors.Join(errs...)
}

// Messages of the errors returned and logged by the flusher.
const (
	flusherBootMessage    = "unable to boot log flusher"
	flusherObserveMessage = "unable to restart log flusher"
	flusherCloseMessage   = "unable to flush log on close"
	flusherFlushMessage   = "unable to flush log"
)

// onObserveError reports the failure to restart the trigger when the
// period changes, which leaves no trigger running, as an error entry, as
// nobody waits for an observer.
func (f *flusher) onObserveError(
	err error,
) {
	f.logger.BroadcastError(flusherObserveMessage, container.Bag{ErrorFieldError: err})
}

// flush is the callback of the trigger, flushing the logger, unless the
// flusher was closed since the trigger fired, as Close flushes it last.
func (f *flusher) flush() error {
	if f.trigger.IsClosed() {
		return nil
	}
	return f.logger.Flush()
}

// onError is the error handler of the trigger. It reports the failed flush
// through the logger that could not be flushed, so that the entry is
// written by the next flush to the streams that still work: the flusher
// carries on rather than going quiet.
func (f *flusher) onError(
	err error,
) {
	if !f.trigger.IsClosed() { // or no flush would write the entry
		f.logger.BroadcastError(flusherFlushMessage, container.Bag{ErrorFieldError: err})
	}
}
