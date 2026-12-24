// Command scheduler_dynamic shows the control of the scheduled jobs while
// the application runs, through the flam.IScheduler of the container:
// listing the jobs and their schedules, rescheduling a job, refusing an
// invalid schedule, pausing and resuming a job, and reconfiguring a job
// by changing its configuration, which the scheduler observes.
//
// Run it from the root of the repository:
//
//	go run ./examples/clock/scheduler_dynamic
//
// It needs no external service. The jobs run every second or so, and the
// example stops the application after about ten seconds, once each change
// has shown its effect.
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
	flamlog "github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/streams/console"
	"github.com/cjdias/flam-in-go/pkg/flam/scheduler"
	"github.com/cjdias/flam-in-go/pkg/flam/watchdog"
)

// job is a flam.IScheduledJob sending its id on runs each time it runs.
type job struct {
	id   string
	runs chan<- string
}

// compile time check that job implements flam.IScheduledJob
var _ flam.IScheduledJob = job{}

// Id returns the id of the job, the key of its configuration.
func (j job) Id() string {
	return j.id
}

// Run reports the run, and ends at once.
func (j job) Run(context.Context) error {
	fmt.Printf("   %s runs at %s\n", j.id, time.Now().Format("15:04:05.000"))
	j.runs <- j.id
	return nil
}

func main() {
	// The configuration, as YAML:
	//
	//	flam:
	//	  scheduler:
	//	    observe: true
	//	    jobs:
	//	      ping:   {schedule: "* * * * * *", seconds: true}
	//	      digest: {schedule: "@daily"}
	//	  log:
	//	    flusher: {period: 100ms}
	//	    streams:
	//	      console: {driver: flam.log.streams.driver.console, level: info, channels: ["flam.scheduler"]}
	values := container.Bag{}
	for path, value := range map[string]any{
		scheduler.JobConfigPath: container.Bag{
			"ping": container.Bag{
				scheduler.ConfigFieldSchedule: "* * * * * *",
				scheduler.ConfigFieldSeconds:  true,
			},
			"digest": container.Bag{scheduler.ConfigFieldSchedule: "@daily"},
		},
		// with observe, the scheduler watches the configuration of the jobs
		// while it runs: changing it, by Set or by reloading a source,
		// reconfigures the jobs whose configuration changed
		scheduler.ObserveConfigPath: true,
		// the scheduler logs each reconfiguration at the info level, on its
		// channel, which this console stream listens to
		flamlog.FlusherPeriodConfigPath: "100ms",
		flamlog.StreamConfigPath + ".console": container.Bag{
			factory.ConfigFieldDriver:   console.Driver,
			console.ConfigFieldLevel:    "info",
			console.ConfigFieldChannels: []any{scheduler.DefaultLogChannel},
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
	for _, b := range []flam.IBundle{watchdog.NewBundle(), scheduler.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}
	runs := make(chan string, 100)
	for _, id := range []string{"ping", "digest"} {
		if err := a.Provide(func() flam.IScheduledJob { return job{id: id, runs: runs} }, dig.Group(scheduler.JobGroup)); err != nil {
			log.Fatal(err)
		}
	}

	// The kennel, the scheduler and the configuration are taken before
	// the run: the application cannot be used from another goroutine
	// while it runs, but they can, being safe for concurrent use.
	var (
		kennel flam.IKennel
		sched  flam.IScheduler
		config flam.IConfig
	)
	if err := a.Invoke(func(k flam.IKennel, s flam.IScheduler, c flam.IConfig) {
		kennel, sched, config = k, s, c
	}); err != nil {
		log.Fatal(err)
	}

	go func() {
		defer func() { _ = kennel.Close() }()
		if err := control(sched, config, runs); err != nil {
			fmt.Println("error:", err)
		}
		fmt.Println("8. closing the kennel, which stops the scheduler")
	}()

	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("9. the application stopped running")
}

// control drives the scheduler while it runs.
func control(sched flam.IScheduler, config flam.IConfig, runs <-chan string) error {
	timeout := time.After(15 * time.Second)
	// wait waits for the next run of the job, skipping the runs of the
	// others.
	wait := func(id string) error {
		for {
			select {
			case got := <-runs:
				if got == id {
					return nil
				}
			case <-timeout:
				return fmt.Errorf("timed out waiting for %s", id)
			}
		}
	}

	if err := wait("ping"); err != nil {
		return err
	}
	// Jobs lists the jobs, and Schedule tells the schedule of a job and
	// whether it is active.
	fmt.Println("1. jobs:", sched.Jobs())
	for _, id := range sched.Jobs() {
		schedule, active, err := sched.Schedule(id)
		if err != nil {
			return err
		}
		next, _ := sched.Next(id)
		fmt.Printf("   %s: %+v active=%v next=%s\n", id, schedule, active, next.Format(time.DateTime))
	}

	// A new schedule is validated before anything changes: an invalid
	// one fails with scheduler.ErrSchedule, leaving the job as it was. An
	// unknown job fails with scheduler.ErrUnknownJob.
	err := sched.Reschedule("digest", flam.CronSchedule{Spec: "every day at noon"})
	fmt.Println("2. invalid schedule refused:", errors.Is(err, scheduler.ErrSchedule), "-", err)
	err = sched.Reschedule("nightly", flam.CronSchedule{Spec: "@daily"})
	fmt.Println("   unknown job refused:", errors.Is(err, scheduler.ErrUnknownJob))

	// Rescheduling replaces the trigger of the job: digest, daily until
	// now, runs every second from now on. A run under way ends as it
	// would, never overlapping a run of the new trigger.
	if err := sched.Reschedule("digest", flam.CronSchedule{Spec: "* * * * * *", Seconds: true}); err != nil {
		return err
	}
	fmt.Println("3. digest rescheduled to every second")
	if err := wait("digest"); err != nil {
		return err
	}

	// SetActive(false) pauses a job: its Next is then the zero time, and
	// it does not run until resumed.
	if err := sched.SetActive("ping", false); err != nil {
		return err
	}
	next, _ := sched.Next("ping")
	fmt.Println("4. ping paused, next is zero:", next.IsZero())
	// A run of ping under way, or reported already, when it was paused
	// ends as it would: the next run of digest, at the next second, marks
	// the end of those. Proving that something does not happen then takes
	// a wait: two more runs of digest, every second, without any of ping.
	if err := wait("digest"); err != nil {
		return err
	}
	paused := true
	for count := 0; count < 2; {
		select {
		case got := <-runs:
			if got == "ping" {
				paused = false
			} else {
				count++
			}
		case <-timeout:
			return errors.New("timed out while ping was paused")
		}
	}
	fmt.Println("   two runs of digest went by without ping:", paused)
	if err := sched.SetActive("ping", true); err != nil {
		return err
	}
	fmt.Println("5. ping resumed")
	if err := wait("ping"); err != nil {
		return err
	}

	// The changes made by the control methods are local to this instance,
	// and last until the configuration of the job changes. With observe,
	// changing the configuration reconfigures the job, as read again from
	// the configuration: here digest goes back to a daily schedule, at
	// 06:00 UTC, and its runs stop.
	if err := config.Set(scheduler.JobConfigPath+".digest", container.Bag{
		scheduler.ConfigFieldSchedule: "0 6 * * *",
		scheduler.ConfigFieldLocation: "UTC",
	}); err != nil {
		return err
	}
	schedule, active, err := sched.Schedule("digest")
	if err != nil {
		return err
	}
	fmt.Printf("6. digest reconfigured from the configuration: %+v active=%v\n", schedule, active)

	// The new trigger computes its first run as it is created, so that
	// Next tells it as soon as the job is reconfigured.
	next, _ = sched.Next("digest")
	fmt.Println("   digest runs next at", next.UTC().Format(time.RFC3339))
	if err := wait("ping"); err != nil {
		return err
	}
	fmt.Println("7. ping still runs every second")
	return nil
}
