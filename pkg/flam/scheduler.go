package flam

import (
	"context"
	"time"
)

// IScheduledJob is a job of an application run periodically, at the times
// matched by the cron expression configured for its id, by the scheduler
// of [github.com/cjdias/flam-in-go/pkg/flam/scheduler]. As an
// [IResource], its Id method returns that id, which must not be empty nor
// hold a dot, being a key of the configuration.
//
// Run runs the job once, until it ends or its context is done: the
// context is cancelled once the timeout configured for the job elapses,
// [context.Cause] then returning an error wrapping the timeout sentinel
// error of [github.com/cjdias/flam-in-go/pkg/flam/scheduler], and when the
// scheduler stops. The scheduler never runs a job twice at once, and
// recovers its panics. A job must not close the scheduler running it.
type IScheduledJob interface {
	IResource

	Run(ctx context.Context) error
}

// IScheduler is the scheduler process of
// [github.com/cjdias/flam-in-go/pkg/flam/scheduler], run by the kennel of
// [github.com/cjdias/flam-in-go/pkg/flam/watchdog], whose jobs can be
// rescheduled, paused and resumed while it runs, a change taking effect
// at once, without restarting the application: the trigger of the job is
// replaced, a run under way ending as it would, and never overlapping a
// run of the new trigger.
//
// A change is local to the instance of the application making it, and
// lasts until the next one, the configuration of the job changing again
// being one when the scheduler observes it. A change made while the
// scheduler does not run is kept for its next run.
//
// The errors are [*Error] values wrapping the sentinel errors of
// [github.com/cjdias/flam-in-go/pkg/flam/scheduler], holding the job id.
// An IScheduler is safe for concurrent use.
type IScheduler interface {
	IWatchdogProcess

	// Jobs returns the ids of the jobs, sorted.
	Jobs() []string

	// Schedule returns the schedule of the job, and whether it is active.
	Schedule(id string) (CronSchedule, bool, error)

	// Next returns the time the job runs next, or the zero time when it
	// is not active, while it runs, while the scheduler does not run, and
	// briefly once rescheduled, until its new trigger computed it.
	Next(id string) (time.Time, error)

	// Reschedule runs the job at the times matched by the schedule from
	// now on, failing, with the schedule of the job left unchanged, when
	// the schedule is invalid.
	Reschedule(id string, schedule CronSchedule) error

	// SetActive resumes the job when active, and pauses it otherwise, a
	// run under way ending as it would.
	SetActive(id string, active bool) error
}
