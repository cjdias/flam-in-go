// Command clock shows the flam.IClock of an application: reading the
// current time, parsing durations, times and locations, waiting with
// timers, tickers and AfterFunc, and replacing the clock with a fake one,
// as the tests of an application do, so that the code reading the time
// through the IClock sees a controlled time.
//
// Run it from the root of the repository:
//
//	go run ./examples/clock/clock
//
// It needs no external service, and ends within a second.
package main

import (
	"fmt"
	"log"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
)

// fixedClock is a fake flam.IClock whose Now always returns the same
// time. It embeds the system clock, so that every other method, such as
// Parse or NewTimer, keeps working, and overrides Now only.
//
// A complete fake clock, as the tests of flam use, would also make its
// timers and tickers fire when its time is advanced by hand: that is why
// the IClock returns its timers and tickers as flam.ITimer and
// flam.ITicker interfaces rather than as *time.Timer and *time.Ticker.
type fixedClock struct {
	flam.IClock

	now time.Time
}

// Now returns the fixed time of the fake clock.
func (c fixedClock) Now() time.Time {
	return c.now
}

// Since is computed from Now, so that it agrees with the fixed time:
// the embedded system clock would compute it from the real time.
func (c fixedClock) Since(t time.Time) time.Duration {
	return c.now.Sub(t)
}

// invoice is a service of the application reading the time through the
// IClock, rather than calling time.Now: a test replacing the clock
// controls the dates the service writes.
type invoice struct {
	clock flam.IClock
}

// issue returns the text of an invoice dated from the clock.
func (i invoice) issue(customer string) string {
	return fmt.Sprintf("invoice for %s, issued on %s", customer, i.clock.Now().Format(time.DateOnly))
}

func main() {
	fmt.Println("== the system clock")
	systemClock()

	fmt.Println("\n== a fake clock, for the tests")
	fakeClock()
}

// systemClock walks through the methods of the IClock provided by the
// clock bundle, which reads the system clock: each method behaves as the
// time package function of the same name.
func systemClock() {
	// The clock bundle is a core bundle, registered by app.New: every
	// application holds an IClock in its container.
	a := app.New(nil)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	err := a.Invoke(func(clock flam.IClock) error {
		// Now holds a monotonic clock reading, so that Since and Until
		// measure elapsed time even when the wall clock changes.
		start := clock.Now()
		fmt.Println("1. Now:", start.Format(time.RFC3339))

		// ParseDuration reads durations as written in the configuration
		// files, such as "1h30m" or "250ms".
		d, err := clock.ParseDuration("1h30m")
		if err != nil {
			return err
		}
		fmt.Println("2. ParseDuration(\"1h30m\"):", d)
		if _, err := clock.ParseDuration("ten minutes"); err != nil {
			fmt.Println("   an invalid duration fails:", err)
		}

		// LoadLocation reads the IANA time zone database; "UTC" needs no
		// database, so that this example runs everywhere.
		utc, err := clock.LoadLocation("UTC")
		if err != nil {
			return err
		}
		// FixedZone makes a location of a fixed offset, in seconds east of
		// UTC, without any database.
		lisbonSummer := clock.FixedZone("WEST", 3600)

		// Date builds a time, normalising the values out of range: the
		// 32nd of October is the 1st of November.
		release := clock.Date(2026, time.October, 32, 9, 30, 0, 0, utc)
		fmt.Println("3. Date(2026-10-32 09:30 UTC):", release.Format(time.RFC3339))
		fmt.Println("   in WEST:", release.In(lisbonSummer).Format(time.RFC3339))

		// Parse reads a formatted time with a layout written with the
		// reference time; ParseInLocation reads a time without zone in
		// the given location.
		parsed, err := clock.Parse(time.RFC3339, "2026-12-24T18:00:00Z")
		if err != nil {
			return err
		}
		local, err := clock.ParseInLocation(time.DateTime, "2026-12-24 18:00:00", lisbonSummer)
		if err != nil {
			return err
		}
		fmt.Println("4. Parse:", parsed.Format(time.RFC3339), "ParseInLocation:", local.Format(time.RFC3339))
		fmt.Println("   Unix(0, 0) in UTC:", clock.Unix(0, 0).In(utc).Format(time.RFC3339))

		// Until is the duration until a time, negative for a time in the
		// past: as start holds a monotonic reading, so does start + 1h,
		// and the result is not affected by changes of the wall clock.
		fmt.Println("5. Until(start + 1h) is under an hour:", clock.Until(start.Add(time.Hour)) < time.Hour)

		// NewTimer fires once on its channel. Stop prevents a running
		// timer from firing, and Reset arms it again, whether it fired,
		// was stopped or still runs.
		timer := clock.NewTimer(time.Hour)
		fmt.Println("6. NewTimer(1h), Stop() stopped it:", timer.Stop())
		timer.Reset(20 * time.Millisecond)
		<-timer.C()
		fmt.Println("   after Reset(20ms) it fired")

		// NewTicker sends the time every period, until stopped. The
		// channel is never closed, so that a receiver never reads a zero
		// time from it.
		ticker := clock.NewTicker(10 * time.Millisecond)
		for i := 1; i <= 3; i++ {
			<-ticker.C()
			fmt.Println("7. tick", i)
		}
		ticker.Stop()

		// AfterFunc calls the function on a goroutine of its own once the
		// duration elapsed: its timer has no channel.
		done := make(chan struct{})
		clock.AfterFunc(10*time.Millisecond, func() { close(done) })
		<-done
		fmt.Println("8. AfterFunc(10ms) called its function")

		// After is the channel of a timer that cannot be stopped, handy
		// in a select bounding a wait.
		select {
		case <-done:
			fmt.Println("9. After(1s) was not needed: done is closed already")
		case <-clock.After(time.Second):
			fmt.Println("9. timed out")
		}

		fmt.Println("10. Since(start):", clock.Since(start) > 0)
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}
}

// fakeClock replaces the IClock of the container with a fixedClock, so
// that the services reading the time through it see a controlled time.
func fakeClock() {
	a := app.New(nil)
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The clock is provided by a core bundle: providing another IClock
	// fails, as the container holds a single value per type. Decorate
	// replaces it instead: the decorator takes the clock of the bundle
	// and returns the one the container hands out from then on. The
	// container accepts a single decorator per type.
	if err := a.Decorate(func(system flam.IClock) flam.IClock {
		return fixedClock{IClock: system, now: time.Date(2026, time.December, 24, 12, 0, 0, 0, time.UTC)}
	}); err != nil {
		log.Fatal(err)
	}

	// The service takes its clock from the container, as any service of
	// the application, and so gets the fake one. The other flam features
	// reading the time, such as the triggers, the logger timestamps or
	// the scheduler, take the decorated clock too.
	if err := a.Provide(func(clock flam.IClock) invoice { return invoice{clock: clock} }); err != nil {
		log.Fatal(err)
	}

	if err := a.Invoke(func(i invoice, clock flam.IClock) {
		fmt.Println("1.", i.issue("ACME"))
		fmt.Println("2. Since(Christmas eve, 06:00):", clock.Since(time.Date(2026, time.December, 24, 6, 0, 0, 0, time.UTC)))
		// The methods the fake does not override still use the system
		// clock, as embedded.
		d, _ := clock.ParseDuration("90s")
		fmt.Println("3. ParseDuration, from the embedded clock:", d)
	}); err != nil {
		log.Fatal(err)
	}
}
