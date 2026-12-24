// Command cron shows the cron triggers of the flam.ICronTriggerFactory of
// an application: triggers calling a callback at the times matched by a
// cron expression, with or without a seconds field, in a time zone; their
// next fire time; and the validation of the schedules.
//
// Run it from the root of the repository:
//
//	go run ./examples/clock/cron
//
// It needs no external service, and ends within about three seconds: its
// trigger fires every second, three times, then is closed.
package main

import (
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/trigger"
)

func main() {
	// The trigger bundle, a core bundle registered by app.New, provides
	// the factory under two types: flam.ITriggerFactory, for the pulse and
	// recurring triggers, and flam.ICronTriggerFactory, which adds the
	// cron triggers. Both are the same factory, sharing the trigger ids.
	a := app.New(nil)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	if err := a.Invoke(run); err != nil {
		log.Fatal(err)
	}
}

// run walks through the cron triggers, with the factory of the container.
func run(crons flam.ICronTriggerFactory) error {
	fmt.Println("== schedules")
	// ValidateCron checks a schedule without creating a trigger, such as
	// a schedule read from a request or the configuration. The id only
	// names the trigger in the error.
	for _, schedule := range []flam.CronSchedule{
		// five fields: minute, hour, day of month, month, day of week;
		// here at 02:30 on the weekdays
		{Spec: "30 2 * * 1-5"},
		// a descriptor
		{Spec: "@daily"},
		// the time zone given by a prefix of the expression, which wins
		// over Location
		{Spec: "CRON_TZ=UTC 0 6 * * *"},
		// the time zone given by Location, loaded through the IClock
		{Spec: "0 6 * * *", Location: "UTC"},
		// six fields need Seconds: second, minute, hour, ...
		{Spec: "*/10 * * * * *", Seconds: true},
		// six fields without Seconds are refused
		{Spec: "*/10 * * * * *"},
		// so is a time zone that cannot be loaded
		{Spec: "@hourly", Location: "Mars/Olympus_Mons"},
	} {
		err := crons.ValidateCron("check", schedule)
		switch {
		case err == nil:
			fmt.Printf("   valid:   %+v\n", schedule)
		case errors.Is(err, trigger.ErrInvalidSchedule):
			fmt.Printf("   invalid: %+v - %v\n", schedule, err)
		default:
			return err
		}
	}

	fmt.Println("\n== a cron trigger firing every second")
	fired := make(chan time.Time, 10)
	// Seconds makes the expression start with a seconds field: "* * * *
	// * *" matches every second. "@every 1s" would do too, @every being
	// rounded down to the second, of 1s at least.
	t, err := crons.NewCron("tick", flam.CronSchedule{Spec: "* * * * * *", Seconds: true, Location: "UTC"},
		func() error {
			fired <- time.Now()
			return nil
		},
		// The failures of the callback are reported to the handlers, as
		// for the other triggers; a failure does not stop the trigger.
		func(err error) { fmt.Println("   failure:", err) },
	)
	if err != nil {
		return err
	}
	// Schedule returns the schedule the trigger was created with, and Next
	// the time it fires next, in the location of the clock times, or the
	// zero time while its callback runs and once it stopped. NewCron
	// computes the first fire time before it returns, so that Next is
	// set right away.
	fmt.Printf("1. trigger %q, schedule %+v\n", t.Id(), t.Schedule())
	fmt.Println("   next fire:", t.Next().Format(time.TimeOnly))

	timeout := time.After(5 * time.Second)
	for i := 1; i <= 3; i++ {
		select {
		case at := <-fired:
			fmt.Printf("2. fire %d at %s\n", i, at.Format("15:04:05.000"))
		case <-timeout:
			return errors.New("the cron trigger did not fire")
		}
	}

	// A cron trigger runs until closed, or until its schedule matches no
	// time anymore. Closing it stops it at once.
	if err := t.Close(); err != nil {
		return err
	}
	fmt.Println("3. closed: running", t.IsRunning(), "next", t.Next().IsZero())

	// The ids are shared with the pulse and recurring triggers of the
	// same factory: the id of a running trigger cannot be used again.
	daily, err := crons.NewCron("daily-report", flam.CronSchedule{Spec: "0 6 * * *", Location: "UTC"}, func() error { return nil })
	if err != nil {
		return err
	}
	defer func() { _ = daily.Close() }()
	fmt.Println("4. daily-report runs next at", daily.Next().UTC().Format(time.RFC3339))
	_, err = crons.NewRecurring("daily-report", time.Minute, func() error { return nil })
	fmt.Println("   a recurring trigger of the same id is refused:", errors.Is(err, trigger.ErrDuplicateID))
	return nil
}
