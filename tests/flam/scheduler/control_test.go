package scheduler

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/scheduler"
	"github.com/cjdias/flam-in-go/pkg/flam/trigger"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// atHourly is the configuration of a job run every hour.
var atHourly = container.Bag{scheduler.ConfigFieldSchedule: "@hourly"}

// atHourlySchedule is the schedule of atHourly.
var atHourlySchedule = flam.CronSchedule{Spec: "@hourly"}

// every returns the schedule of the interval.
func every(interval string) flam.CronSchedule {
	return flam.CronSchedule{Spec: "@every " + interval}
}

// newControl returns the scheduler of an application of the options, the
// one the kennel runs, its clock and its configuration.
func newControl(t *testing.T, o options) (flam.IScheduler, *testutil.Clock, flam.IConfig) {
	t.Helper()
	a, clock := newApp(t, o)
	var s flam.IScheduler
	var c flam.IConfig
	testutil.NoError(t, a.Invoke(func(provided flam.IScheduler, config flam.IConfig) {
		s, c = provided, config
	}))
	t.Cleanup(func() { _ = s.Close() })
	return s, clock, c
}

// assertNext asserts the time the job runs next, waiting for a trigger
// just created to compute it.
func assertNext(t *testing.T, s flam.IScheduler, id string, want time.Time) {
	t.Helper()
	var next time.Time
	var err error
	ok := false
	deadline := time.Now().Add(patience)
	for !ok && time.Now().Before(deadline) {
		next, err = s.Next(id)
		testutil.NoError(t, err)
		if ok = next.Equal(want); !ok {
			runtime.Gosched()
		}
	}
	testutil.Equal(t, "Next()", next, want)
}

func Test_Control(t *testing.T) {
	t.Run("should be the process run by the kennel", func(t *testing.T) {
		a, _ := newApp(t, options{
			values: map[string]any{scheduler.JobConfigPath + ".a": atHourly},
			jobs:   []flam.IScheduledJob{newJob("a", nil)},
		})
		ps, err := processes(a)
		testutil.NoError(t, err)
		testutil.NoError(t, a.Invoke(func(s flam.IScheduler) {
			testutil.Equal(t, "same process", testutil.SamePointer(s, ps[0]), true)
		}))
	})

	t.Run("should be provided without job, out of the kennel", func(t *testing.T) {
		a, _ := newApp(t, options{})
		ps, err := processes(a)
		testutil.NoError(t, err)
		testutil.Equal(t, "processes", len(ps), 0)
		testutil.NoError(t, a.Invoke(func(s flam.IScheduler) {
			testutil.Equal(t, "Jobs()", len(s.Jobs()), 0)
		}))
	})

	t.Run("should list the jobs and read their schedule", func(t *testing.T) {
		s, _, _ := newControl(t, options{
			values: map[string]any{
				scheduler.JobConfigPath + ".b": container.Bag{scheduler.ConfigFieldSchedule: "0 6 * * *", scheduler.ConfigFieldLocation: "UTC"},
				scheduler.JobConfigPath + ".a": container.Bag{scheduler.ConfigFieldSchedule: "@daily", scheduler.ConfigFieldActive: false},
			},
			jobs: []flam.IScheduledJob{newJob("b", nil), newJob("a", nil)},
		})
		testutil.Equal(t, "Jobs()", s.Jobs(), []string{"a", "b"})
		for _, tc := range []struct {
			id       string
			schedule flam.CronSchedule
			active   bool
		}{
			{"b", flam.CronSchedule{Spec: "0 6 * * *", Location: "UTC"}, true},
			{"a", flam.CronSchedule{Spec: "@daily"}, false},
		} {
			t.Run(tc.id, func(t *testing.T) {
				schedule, active, err := s.Schedule(tc.id)
				testutil.NoError(t, err)
				testutil.Equal(t, "schedule", schedule, tc.schedule)
				testutil.Equal(t, "active", active, tc.active)
			})
		}
	})

	t.Run("should fail on an unknown job", func(t *testing.T) {
		s, _, _ := newControl(t, options{
			values: map[string]any{scheduler.JobConfigPath + ".a": atHourly},
			jobs:   []flam.IScheduledJob{newJob("a", nil)},
		})
		for _, tc := range []struct {
			name    string
			call    func() error
			message string
		}{
			{"Schedule", func() error { _, _, err := s.Schedule("x"); return err }, "unable to read scheduled job"},
			{"Next", func() error { _, err := s.Next("x"); return err }, "unable to read scheduled job"},
			{"Reschedule", func() error { return s.Reschedule("x", every("1m")) }, "unable to reconfigure scheduled job"},
			{"SetActive", func() error { return s.SetActive("x", false) }, "unable to reconfigure scheduled job"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				testutil.Error(t, tc.call(), scheduler.ErrUnknownJob, tc.message+": unknown scheduled job",
					map[string]any{scheduler.ErrorFieldID: "x"})
			})
		}
	})

	t.Run("should run the job at the new schedule once rescheduled while running", func(t *testing.T) {
		a := newJob("a", nil)
		s, clock, _ := newControl(t, options{
			values: map[string]any{scheduler.JobConfigPath + ".a": atHourly},
			jobs:   []flam.IScheduledJob{a},
		})
		run(t, s)
		timers(t, clock, 1)
		assertNext(t, s, "a", start.Add(time.Hour))

		testutil.NoError(t, s.Reschedule("a", every("10m")))
		timers(t, clock, 1)
		assertNext(t, s, "a", start.Add(10*time.Minute))
		schedule, _, err := s.Schedule("a")
		testutil.NoError(t, err)
		testutil.Equal(t, "schedule", schedule, every("10m"))

		clock.Advance(10 * time.Minute)
		receive(t, "run of a", a.runs)
		assertNext(t, s, "a", start.Add(20*time.Minute))
	})

	t.Run("should keep the schedule when the new one is invalid", func(t *testing.T) {
		s, clock, _ := newControl(t, options{
			values: map[string]any{scheduler.JobConfigPath + ".a": atHourly},
			jobs:   []flam.IScheduledJob{newJob("a", nil)},
		})
		run(t, s)
		timers(t, clock, 1)

		err := s.Reschedule("a", flam.CronSchedule{Spec: "not a cron"})
		if !errors.Is(err, scheduler.ErrSchedule) || !errors.Is(err, trigger.ErrInvalidSchedule) {
			t.Fatalf("Reschedule() = %v, want scheduler.ErrSchedule and trigger.ErrInvalidSchedule", err)
		}
		testutil.Context(t, asFlamError(t, err), map[string]any{scheduler.ErrorFieldID: "a"})
		schedule, _, _ := s.Schedule("a")
		testutil.Equal(t, "schedule", schedule, atHourlySchedule)
		assertNext(t, s, "a", start.Add(time.Hour))
	})

	t.Run("should signal the failure to create the trigger of the new schedule", func(t *testing.T) {
		l := newLogger()
		a, clock := newApp(t, options{
			values: map[string]any{scheduler.JobConfigPath + ".a": atHourly},
			jobs:   []flam.IScheduledJob{newJob("a", nil)},
			logger: l,
		})
		var s flam.IScheduler
		var triggers flam.ITriggerFactory
		testutil.NoError(t, a.Invoke(func(provided flam.IScheduler, f flam.ITriggerFactory) {
			s, triggers = provided, f
		}))
		t.Cleanup(func() { _ = s.Close() })
		run(t, s)
		timers(t, clock, 1)
		testutil.NoError(t, triggers.Close()) // refusing the trigger of the new schedule

		err := s.Reschedule("a", every("10m"))
		if !errors.Is(err, scheduler.ErrSchedule) || !errors.Is(err, trigger.ErrClosed) {
			t.Fatalf("Reschedule() = %v, want scheduler.ErrSchedule and trigger.ErrClosed", err)
		}
		e := l.next(t, flam.LogError, "scheduled job reconfiguration failed", "a")
		testutil.Equal(t, "error", e.ctx[scheduler.ContextFieldError], any(err))
		assertNext(t, s, "a", time.Time{})
	})

	t.Run("should pause and resume the job", func(t *testing.T) {
		a := newJob("a", nil)
		s, clock, _ := newControl(t, options{
			values: map[string]any{scheduler.JobConfigPath + ".a": atHourly},
			jobs:   []flam.IScheduledJob{a},
		})
		run(t, s)
		timers(t, clock, 1)

		testutil.NoError(t, s.SetActive("a", false))
		timers(t, clock, 0)
		assertNext(t, s, "a", time.Time{})
		_, active, _ := s.Schedule("a")
		testutil.Equal(t, "active", active, false)
		clock.Advance(time.Hour)
		staysQuiet(t, "run of a", a.runs)

		testutil.NoError(t, s.SetActive("a", true))
		timers(t, clock, 1)
		assertNext(t, s, "a", start.Add(2*time.Hour))
		clock.Advance(time.Hour)
		receive(t, "run of a", a.runs)
	})

	t.Run("should keep a change made while not running for the next run", func(t *testing.T) {
		s, clock, _ := newControl(t, options{
			values: map[string]any{scheduler.JobConfigPath + ".a": atHourly},
			jobs:   []flam.IScheduledJob{newJob("a", nil)},
		})
		testutil.NoError(t, s.Reschedule("a", every("10m")))
		assertNext(t, s, "a", time.Time{})

		run(t, s)
		timers(t, clock, 1)
		assertNext(t, s, "a", start.Add(10*time.Minute))
	})

	t.Run("should not run the job twice at once across a rescheduling", func(t *testing.T) {
		release := make(chan struct{})
		a := newJob("a", func(context.Context) error {
			<-release
			return nil
		})
		l := newLogger()
		s, clock, _ := newControl(t, options{
			values: map[string]any{scheduler.JobConfigPath + ".a": atHourly},
			jobs:   []flam.IScheduledJob{a},
			logger: l,
		})
		run(t, s)
		timers(t, clock, 1)
		clock.Advance(time.Hour)
		receive(t, "run of a", a.runs)
		l.next(t, flam.LogInfo, "scheduled job started", "a")

		testutil.NoError(t, s.Reschedule("a", every("1m")))
		l.next(t, flam.LogInfo, "scheduled job reconfigured", "a")
		timers(t, clock, 1)
		clock.Advance(time.Minute)
		l.next(t, flam.LogDebug, "scheduled job skipped", "a")
		staysQuiet(t, "run of a", a.runs)

		close(release)
		l.next(t, flam.LogInfo, "scheduled job done", "a")
		timers(t, clock, 1)
		clock.Advance(time.Minute)
		receive(t, "run of a", a.runs)
	})

	t.Run("should signal nothing when the change keeps the job as it is", func(t *testing.T) {
		l := newLogger()
		s, _, _ := newControl(t, options{
			values: map[string]any{scheduler.JobConfigPath + ".a": atHourly},
			jobs:   []flam.IScheduledJob{newJob("a", nil)},
			logger: l,
		})
		testutil.NoError(t, s.Reschedule("a", atHourlySchedule))
		testutil.NoError(t, s.SetActive("a", true))
		staysQuiet(t, "log entry", l.entries)
	})

	t.Run("should fail to change a job once closed", func(t *testing.T) {
		s, _, _ := newControl(t, options{
			values: map[string]any{scheduler.JobConfigPath + ".a": atHourly},
			jobs:   []flam.IScheduledJob{newJob("a", nil)},
		})
		testutil.NoError(t, s.Close())
		for _, tc := range []struct {
			name string
			call func() error
		}{
			{"Reschedule", func() error { return s.Reschedule("a", every("1m")) }},
			{"SetActive", func() error { return s.SetActive("a", false) }},
		} {
			t.Run(tc.name, func(t *testing.T) {
				testutil.Error(t, tc.call(), scheduler.ErrClosed,
					"unable to reconfigure scheduled job: scheduler closed",
					map[string]any{scheduler.ErrorFieldID: "a"})
			})
		}
	})
}

func Test_Observe(t *testing.T) {
	// observing returns the options of a scheduler observing the
	// configuration of the jobs a and b, run hourly, with the logger.
	observing := func(l flam.ILogger, a, b flam.IScheduledJob) options {
		return options{
			values: map[string]any{
				scheduler.ObserveConfigPath:    true,
				scheduler.JobConfigPath + ".a": atHourly,
				scheduler.JobConfigPath + ".b": atHourly,
			},
			jobs:   []flam.IScheduledJob{a, b},
			logger: l,
		}
	}

	t.Run("should declare its paths and observer ids", func(t *testing.T) {
		testutil.Equal(t, "ObserveConfigPath", scheduler.ObserveConfigPath, "flam.scheduler.observe")
		testutil.Equal(t, "JobObserverId", scheduler.JobObserverId, "flam.scheduler.observer.jobs")
		testutil.Equal(t, "JobDefaultsObserverId", scheduler.JobDefaultsObserverId, "flam.scheduler.observer.defaults.jobs")
		testutil.Equal(t, "ErrUnknownJob", scheduler.ErrUnknownJob.Error(), "unknown scheduled job")
		testutil.Equal(t, "ErrObserve", scheduler.ErrObserve.Error(), "unable to observe scheduled job configuration")
	})

	t.Run("should reconfigure the jobs once their configuration changes", func(t *testing.T) {
		l := newLogger()
		s, clock, c := newControl(t, observing(l, newJob("a", nil), newJob("b", nil)))
		run(t, s)
		timers(t, clock, 2)

		for _, tc := range []struct {
			name   string
			path   string
			value  any
			next   time.Time
			timers int
		}{
			{"schedule", scheduler.JobConfigPath + ".a." + scheduler.ConfigFieldSchedule, "@every 10m", start.Add(10 * time.Minute), 2},
			{"pause", scheduler.JobConfigPath + ".a." + scheduler.ConfigFieldActive, false, time.Time{}, 1},
			{"resume", scheduler.JobConfigPath + ".a." + scheduler.ConfigFieldActive, true, start.Add(10 * time.Minute), 2},
		} {
			t.Run(tc.name, func(t *testing.T) {
				testutil.NoError(t, c.Set(tc.path, tc.value))
				l.next(t, flam.LogInfo, "scheduled job reconfigured", "a")
				timers(t, clock, tc.timers)
				assertNext(t, s, "a", tc.next)
				assertNext(t, s, "b", start.Add(time.Hour))
			})
		}
	})

	t.Run("should reconfigure the jobs once their defaults change", func(t *testing.T) {
		l := newLogger()
		s, clock, c := newControl(t, observing(l, newJob("a", nil), newJob("b", nil)))
		run(t, s)
		timers(t, clock, 2)

		testutil.NoError(t, c.Set(scheduler.DefaultTimeoutConfigPath, "1m"))
		l.next(t, flam.LogInfo, "scheduled job reconfigured", "a")
		l.next(t, flam.LogInfo, "scheduled job reconfigured", "b")
	})

	t.Run("should keep the job as it is when its configuration is invalid", func(t *testing.T) {
		l := newLogger()
		s, clock, c := newControl(t, observing(l, newJob("a", nil), newJob("b", nil)))
		run(t, s)
		timers(t, clock, 2)

		testutil.NoError(t, c.Set(scheduler.JobConfigPath+".a."+scheduler.ConfigFieldSchedule, "not a cron"))
		e := l.next(t, flam.LogError, "scheduled job reconfiguration failed", "a")
		if err, _ := e.ctx[scheduler.ContextFieldError].(error); !errors.Is(err, scheduler.ErrSchedule) {
			t.Fatalf("error = %v, want scheduler.ErrSchedule", e.ctx[scheduler.ContextFieldError])
		}
		assertNext(t, s, "a", start.Add(time.Hour))
	})

	t.Run("should keep a change of the control methods until the configuration of the job changes", func(t *testing.T) {
		l := newLogger()
		s, clock, c := newControl(t, observing(l, newJob("a", nil), newJob("b", nil)))
		run(t, s)
		timers(t, clock, 2)
		testutil.NoError(t, s.Reschedule("a", every("10m")))
		l.next(t, flam.LogInfo, "scheduled job reconfigured", "a")

		testutil.NoError(t, c.Set(scheduler.JobConfigPath+".b."+scheduler.ConfigFieldSchedule, "@every 2h"))
		l.next(t, flam.LogInfo, "scheduled job reconfigured", "b")
		assertNext(t, s, "a", start.Add(10*time.Minute))

		testutil.NoError(t, c.Set(scheduler.JobConfigPath+".a."+scheduler.ConfigFieldSchedule, "@every 30m"))
		l.next(t, flam.LogInfo, "scheduled job reconfigured", "a")
		assertNext(t, s, "a", start.Add(30*time.Minute))
	})

	t.Run("should not reconfigure a job once closed while reading its configuration", func(t *testing.T) {
		gate := &gatedLockers{
			lockers: &lockers{lockers: map[string]flam.ILocker{"main": newLocker()}},
			entered: make(chan struct{}),
			release: make(chan struct{}),
		}
		l := newLogger()
		o := observing(l, newJob("a", nil), newJob("b", nil))
		o.values[scheduler.JobConfigPath+".a"] = container.Bag{
			scheduler.ConfigFieldSchedule:  "@hourly",
			scheduler.ConfigFieldSingleton: true,
			scheduler.ConfigFieldLocker:    "main",
		}
		o.lockers = gate
		s, clock, c := newControl(t, o)
		_, result := run(t, s)
		timers(t, clock, 2)

		gate.armed.Store(true) // the reload of a waits for its locker
		set := make(chan error, 1)
		go func() { set <- c.Set(scheduler.JobConfigPath+".a."+scheduler.ConfigFieldSchedule, "@every 10m") }()
		receive(t, "locker of a", gate.entered)
		closed := make(chan error, 1)
		go func() { closed <- s.Close() }()
		testutil.Eventually(t, "closed", patience, func() bool {
			return errors.Is(s.SetActive("b", true), scheduler.ErrClosed) // b is active already
		})
		close(gate.release)

		testutil.NoError(t, receive(t, "Set()", set))
		testutil.NoError(t, receive(t, "Close()", closed))
		testutil.NoError(t, receive(t, "result", result))
		schedule, _, err := s.Schedule("a")
		testutil.NoError(t, err)
		testutil.Equal(t, "schedule", schedule, atHourlySchedule)
		staysQuiet(t, "log entry", l.entries)
	})

	t.Run("should not observe the configuration unless set to", func(t *testing.T) {
		s, clock, c := newControl(t, options{
			values: map[string]any{scheduler.JobConfigPath + ".a": atHourly},
			jobs:   []flam.IScheduledJob{newJob("a", nil)},
		})
		run(t, s)
		timers(t, clock, 1)
		testutil.NoError(t, c.Set(scheduler.JobConfigPath+".a."+scheduler.ConfigFieldSchedule, "@every 10m"))
		testutil.Equal(t, "HasObserver()", c.HasObserver(scheduler.JobObserverId, scheduler.JobConfigPath), false)
		assertNext(t, s, "a", start.Add(time.Hour))
	})

	t.Run("should observe the configuration while running only", func(t *testing.T) {
		s, clock, c := newControl(t, observing(nil, newJob("a", nil), newJob("b", nil)))
		cancel, result := run(t, s)
		timers(t, clock, 2)
		for _, tc := range []struct {
			id   string
			path string
		}{
			{scheduler.JobObserverId, scheduler.JobConfigPath},
			{scheduler.JobDefaultsObserverId, scheduler.JobDefaultsConfigPath},
		} {
			t.Run(tc.id, func(t *testing.T) {
				testutil.Equal(t, "HasObserver()", c.HasObserver(tc.id, tc.path), true)
			})
		}

		cancel()
		testutil.NoError(t, receive(t, "result", result))
		testutil.Equal(t, "HasObserver()", c.HasObserver(scheduler.JobObserverId, scheduler.JobConfigPath), false)
		testutil.Equal(t, "HasObserver()", c.HasObserver(scheduler.JobDefaultsObserverId, scheduler.JobDefaultsConfigPath), false)
	})

	t.Run("should fail to run when an observer id is in use", func(t *testing.T) {
		s, _, c := newControl(t, observing(nil, newJob("a", nil), newJob("b", nil)))
		testutil.NoError(t, c.AddObserver(scheduler.JobDefaultsObserverId, "other", func(_, _ any) {}))

		_, result := run(t, s)
		err := receive(t, "result", result)
		if !errors.Is(err, scheduler.ErrObserve) {
			t.Fatalf("Run() = %v, want scheduler.ErrObserve", err)
		}
		testutil.Equal(t, "HasObserver()", c.HasObserver(scheduler.JobObserverId, scheduler.JobConfigPath), false)
	})

	t.Run("should fail on an observe flag that is not a bool", func(t *testing.T) {
		err := provideErr(t, options{
			values: map[string]any{
				scheduler.ObserveConfigPath:    "yes",
				scheduler.JobConfigPath + ".a": atHourly,
			},
			jobs: []flam.IScheduledJob{newJob("a", nil)},
		})
		if !errors.Is(err, scheduler.ErrInvalidField) {
			t.Fatalf("error = %v, want scheduler.ErrInvalidField", err)
		}
	})
}
