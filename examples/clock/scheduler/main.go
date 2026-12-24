// Command scheduler shows the scheduled jobs of an application: jobs
// provided to the container, each run by the scheduler at the times
// matched by the cron expression configured for its id, with a timeout
// cancelling the context of a run too long, a singleton job running on a
// single instance at a time thanks to a lock, a job left inactive, and
// the entries the scheduler logs for each run.
//
// Run it from the root of the repository:
//
//	go run ./examples/clock/scheduler
//
// It needs no external service: the singleton job takes its lock from an
// in-process memory locker. The jobs run every second, and the example
// stops the application after a few seconds, once each job has shown its
// behaviour.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/lock"
	"github.com/cjdias/flam-in-go/pkg/flam/lock/lockers/memory"
	flamlog "github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/streams/console"
	"github.com/cjdias/flam-in-go/pkg/flam/scheduler"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// job is a flam.IScheduledJob: an id, which names its configuration at
// scheduler.JobConfigPath, and a Run method, called by the scheduler at
// each time matched by its schedule. The run function is given the
// number of the run, from 1, so that the jobs of the example change their
// behaviour along the runs.
type job struct {
	id    string
	runs  int
	run   func(ctx context.Context, n int) error
	event chan<- string
}

// compile time check that *job implements flam.IScheduledJob
var _ flam.IScheduledJob = (*job)(nil)

// Id returns the id of the job, which must not be empty nor hold a dot,
// being a key of the configuration.
func (j *job) Id() string {
	return j.id
}

// Run runs the job once. The scheduler never runs a job twice at once, so
// the counter needs no lock. The context is cancelled once the timeout of
// the job elapsed, and when the scheduler stops: a job doing long work
// must watch it.
func (j *job) Run(ctx context.Context) error {
	j.runs++
	err := j.run(ctx, j.runs)
	j.event <- fmt.Sprintf("%s#%d", j.id, j.runs)
	return err
}

func main() {
	// The configuration, as YAML:
	//
	//	flam:
	//	  scheduler:
	//	    jobs:
	//	      report:      {schedule: "* * * * * *", seconds: true}
	//	      slow-export: {schedule: "* * * * * *", seconds: true, timeout: 300ms}
	//	      cleanup:     {schedule: "* * * * * *", seconds: true, singleton: true, locker: local, lock_ttl: 10s}
	//	      legacy:      {schedule: "@hourly", active: false}
	//	  lock:
	//	    lockers:
	//	      local: {driver: flam.lock.lockers.driver.memory}
	//	  log:
	//	    flusher: {period: 100ms}
	//	    streams:
	//	      console: {driver: flam.log.streams.driver.console, level: debug, channels: ["*"]}
	everySecond := container.Bag{
		// six fields, as seconds is true: every second
		scheduler.ConfigFieldSchedule: "* * * * * *",
		scheduler.ConfigFieldSeconds:  true,
	}
	with := func(fields container.Bag) container.Bag {
		b := everySecond.Clone().(container.Bag)
		for k, v := range fields {
			b[k] = v
		}
		return b
	}
	values := container.Bag{}
	for path, value := range map[string]any{
		scheduler.JobConfigPath: container.Bag{
			// a job without options: run every second
			"report": everySecond,
			// the context of a run is cancelled once 300ms elapsed
			"slow-export": with(container.Bag{scheduler.ConfigFieldTimeout: "300ms"}),
			// a run first acquires the lock of the job from the locker
			// "local", and is skipped when another instance holds it
			"cleanup": with(container.Bag{
				scheduler.ConfigFieldSingleton: true,
				scheduler.ConfigFieldLocker:    "local",
				scheduler.ConfigFieldLockTTL:   "10s",
			}),
			// an inactive job is known to the scheduler, but never run
			"legacy": container.Bag{
				scheduler.ConfigFieldSchedule: "@hourly",
				scheduler.ConfigFieldActive:   false,
			},
		},
		// the memory locker holds its locks in the process: it excludes
		// the goroutines of this instance only, enough for the example;
		// several instances would share a redis locker instead
		lock.LockerConfigPath + ".local": container.Bag{factory.ConfigFieldDriver: memory.Driver},
		// a console stream keeping every channel down to debug, so that
		// the entries of the scheduler, on its channel "flam.scheduler",
		// are printed, flushed every 100ms
		flamlog.FlusherPeriodConfigPath: "100ms",
		flamlog.StreamConfigPath + ".console": container.Bag{
			factory.ConfigFieldDriver:   console.Driver,
			console.ConfigFieldLevel:    "debug",
			console.ConfigFieldChannels: []any{flamlog.AllChannels},
		},
	} {
		if err := values.Set(path, value); err != nil {
			log.Fatal(err)
		}
	}

	a := app.New(values)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The scheduler is a process of the kennel of the watchdog bundle,
	// which runs it when the application runs; the singleton jobs take
	// their lockers from the locker factory of the lock bundle, here with
	// the memory driver only.
	for _, b := range []flam.IBundle{
		watchdog.NewBundle(),
		lock.NewBundle(),
		memory.NewBundle(),
		scheduler.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}

	// The jobs are provided in the scheduler.JobGroup container group,
	// each by its own provider, so that they may come from any bundle.
	events := make(chan string, 100)
	jobs := []*job{
		{id: "report", event: events, run: func(context.Context, int) error {
			fmt.Println("   report: the daily figures are sent")
			return nil
		}},
		{id: "slow-export", event: events, run: func(ctx context.Context, n int) error {
			if n > 1 {
				fmt.Println("   slow-export: done at once this time")
				return nil
			}
			// The first run takes longer than its timeout: its context is
			// cancelled, and context.Cause tells why, an error wrapping
			// scheduler.ErrTimeout. Returning it, the scheduler logs the
			// failure once, as "scheduled job timed out", rather than
			// the timeout joined to the same timeout returned by the job.
			<-ctx.Done()
			cause := context.Cause(ctx)
			fmt.Println("   slow-export: cancelled, timeout:", errors.Is(cause, scheduler.ErrTimeout), "-", cause)
			return cause
		}},
		{id: "cleanup", event: events, run: func(context.Context, int) error {
			fmt.Println("   cleanup: the lock is ours, cleaning up")
			return nil
		}},
		{id: "legacy", event: events, run: func(context.Context, int) error { return nil }},
	}
	for _, j := range jobs {
		if err := a.Provide(func() flam.IScheduledJob { return j }, dig.Group(scheduler.JobGroup)); err != nil {
			log.Fatal(err)
		}
	}

	// The application cannot be used from another goroutine while it
	// runs, so the kennel, the scheduler and the locker are taken from the
	// container before. Taking the scheduler validates the schedules: a
	// typo in a cron expression fails here, as it would fail the boot.
	var (
		kennel flam.IKennel
		sched  flam.IScheduler
		locker flam.ILocker
	)
	if err := a.Invoke(func(k flam.IKennel, s flam.IScheduler, lockers flam.ILockerFactory) error {
		kennel, sched = k, s
		var err error
		locker, err = lockers.Get("local")
		return err
	}); err != nil {
		log.Fatal(err)
	}
	fmt.Println("1. jobs:", sched.Jobs())

	// Another instance of the application holding the lock of the
	// singleton job is played by main, acquiring it first: the lock key is
	// scheduler.LockKeyPrefix followed by the job id.
	held, ok, err := locker.TryAcquire(context.Background(), scheduler.LockKeyPrefix+"cleanup", time.Minute)
	if err != nil || !ok {
		log.Fatal("unable to acquire the lock of cleanup: ", err)
	}
	fmt.Println("2. main holds the lock of cleanup: its runs are skipped (see the debug entries)")

	// The scenario runs on a goroutine of its own, since a.Run blocks
	// until the kennel ends: it waits for the runs it expects, then closes
	// the kennel, which stops the scheduler, cancelling the runs under way
	// and waiting for them, and so ends a.Run.
	go func() {
		defer func() { _ = kennel.Close() }()
		timeout := time.After(15 * time.Second)
		seen := map[string]bool{}
		wait := func(names ...string) bool {
			for _, name := range names {
				for !seen[name] {
					select {
					case e := <-events:
						seen[e] = true
					case <-timeout:
						fmt.Println("timed out waiting for", name)
						return false
					}
				}
			}
			return true
		}
		if !wait("report#1", "report#2") {
			return
		}
		// Next is the zero time while the job runs, so it may be zero
		// here, at the very second the jobs fire.
		next, _ := sched.Next("report")
		fmt.Println("3. report ran twice; it runs next at", next.Format(time.TimeOnly), "(zero while it runs)")
		next, _ = sched.Next("legacy")
		fmt.Println("   legacy is inactive: next is zero:", next.IsZero())

		// Releasing the lock lets the next run of cleanup acquire it.
		if err := held.Release(context.Background()); err != nil {
			fmt.Println("release:", err)
		}
		fmt.Println("4. main released the lock of cleanup")
		if !wait("cleanup#1", "slow-export#2") {
			return
		}
		fmt.Println("5. every job showed its behaviour: closing the kennel")
	}()

	// Run boots the application, then runs the kennel, and so the
	// scheduler, until the kennel is closed. Its error joins the failures
	// of the jobs whose last run failed: slow-export succeeded on its
	// second run, so there is none.
	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("6. the application stopped running")
}
