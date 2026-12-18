// Package scheduler is the scheduler feature: the bundle returned from
// [NewBundle] adds to the kennel of
// [github.com/cjdias/flam-in-go/pkg/flam/watchdog] a process running the
// [github.com/cjdias/flam-in-go/pkg/flam.IScheduledJob] values the
// application provides in the [JobGroup] container group, each at the
// times matched by the cron expression configured for its id at
// [JobConfigPath], such as:
//
//	flam:
//	  scheduler:
//	    jobs:
//	      report: {schedule: "CRON_TZ=Europe/Lisbon 0 6 * * 1-5", timeout: 10m}
//	      cleanup: {schedule: "@every 15m", singleton: true, locker: redis}
//	      legacy: {schedule: "@hourly", active: false}
//
// Each active job is run by a cron trigger of the
// [github.com/cjdias/flam-in-go/pkg/flam.ICronTriggerFactory] of
// [github.com/cjdias/flam-in-go/pkg/flam/trigger], so its timing is read
// from the [github.com/cjdias/flam-in-go/pkg/flam.IClock] of the
// container, and follows the overlap policy of the triggers: a job is
// never run twice at once, the times matched while it runs being skipped.
//
// A run of a job is given a context cancelled once its timeout elapses,
// if any, and when the scheduler stops. A singleton job runs on a single
// instance of the application at a time: each run first tries to acquire
// its lock from the
// [github.com/cjdias/flam-in-go/pkg/flam.ILocker] configured for it, and
// is skipped when another instance holds it, the lock being released once
// the run ends, and the context of the run being cancelled once the lock
// is lost, as another instance may then run the job. The lock ttl cannot
// be shorter than the timeout of the job. As the instances fire at the
// same times, their clocks should be synchronised, a run shorter than
// their skew letting a late instance acquire the released lock and run
// the job again.
//
// The scheduler recovers the panics of the jobs, and signals, when the
// container holds a [github.com/cjdias/flam-in-go/pkg/flam.ILogger], the
// start and the end of each run at the info level, its failure, an error,
// a panic, a timeout or a lock failure, at the error level, and its skip
// at the debug level, with the job id, the duration of the run and the
// failure in the context. Closing the scheduler, as the kennel does when
// it closes, stops the triggers, cancels the context of the runs under
// way, and waits for them to end. Its run then returns the failures of
// the jobs whose last run failed, joined, so that they are not lost
// without logger, a run ended by the closing not counting.
//
// The schedules are validated by the ICronTriggerFactory when the process
// is created, so that an invalid cron expression or location fails the
// boot of the application, with an error wrapping [ErrSchedule].
//
// # Dynamic scheduling
//
// The process is also the
// [github.com/cjdias/flam-in-go/pkg/flam.IScheduler] of the container,
// whose jobs can be rescheduled, paused and resumed while the application
// runs, such as from an administration endpoint:
//
//	err := s.Reschedule("report", flam.CronSchedule{Spec: "@every 30m"})
//	err = s.SetActive("cleanup", false)
//
// A new schedule is validated before anything changes, an invalid one
// failing with [ErrSchedule] and leaving the job as it was. The trigger of
// the job is then replaced: a run under way ends as it would, and a time
// matched by the new schedule while it runs is skipped, so that a job is
// never run twice at once. A change made while the process does not run
// is kept for its next run.
//
// When [ObserveConfigPath] is true, the process also observes, while it
// runs, the configuration of the jobs and its defaults, with the
// configuration observers of ids [JobObserverId] and
// [JobDefaultsObserverId], so that changing it, by Set or by reloading a
// configuration source, reconfigures the jobs whose configuration
// changed, as read again from the configuration: their schedule, but also
// their activity, timeout and lock. A configuration that cannot be read,
// such as an invalid schedule, leaves the job as it was, its failure
// signalled at the error level. A change made by the control methods lasts
// until the configuration of its job changes, the last change winning.
//
// The changes are local to the instance making them, and are not kept
// across the restarts of the application: to reschedule a job on every
// instance, change the configuration of a source they share and observe
// it, or apply the change on each instance, such as from a message of a
// broker. Each reconfiguration is signalled at the info level.
package scheduler
