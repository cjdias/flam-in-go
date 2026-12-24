// Command triggers shows the flam.ITriggerFactory of an application: the
// pulse triggers, calling a callback once after a delay, and the
// recurring triggers, calling it every period; the error handlers
// receiving the failures and panics of the callbacks; closing a trigger,
// from outside or from its own callback; and the errors of the creation
// methods.
//
// Run it from the root of the repository:
//
//	go run ./examples/clock/triggers
//
// It needs no external service, and ends within a second: the triggers use
// delays of a few milliseconds, and the example waits for their callbacks
// on channels rather than sleeping.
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

// errReport is the error the failing callback returns.
var errReport = errors.New("report service unavailable")

func main() {
	// The trigger bundle is a core bundle, registered by app.New: every
	// application holds an ITriggerFactory in its container. Its triggers
	// wait through the IClock of the container, so that a fake clock
	// decorating it controls when they fire in the tests.
	a := app.New(nil)
	// Closing the application closes the factory, and so every trigger
	// still running.
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	if err := a.Invoke(run); err != nil {
		log.Fatal(err)
	}
}

// run walks through the triggers, with the factory of the container.
func run(triggers flam.ITriggerFactory) error {
	if err := pulse(triggers); err != nil {
		return err
	}
	if err := recurring(triggers); err != nil {
		return err
	}
	if err := failures(triggers); err != nil {
		return err
	}
	return creationErrors(triggers)
}

// pulse creates a pulse trigger: it calls its callback once, on a
// goroutine of its own, once the delay elapsed, then stops running.
func pulse(triggers flam.ITriggerFactory) error {
	fmt.Println("== pulse")
	fired := make(chan struct{})
	t, err := triggers.NewPulse("welcome-mail", 20*time.Millisecond, func() error {
		fmt.Println("2. the pulse fires, once: sending the welcome mail")
		close(fired)
		return nil
	})
	if err != nil {
		return err
	}
	// Id is the id given at creation, unique among the running triggers
	// of the factory, and Delay the delay before the pulse fires.
	fmt.Printf("1. pulse %q created, delay %v, running %v\n", t.Id(), t.Delay(), t.IsRunning())
	<-fired

	// The id of a trigger that stopped running can be used again; a pulse
	// stops once its callback returned, so the example waits for that.
	for t.IsRunning() {
		time.Sleep(time.Millisecond)
	}
	fmt.Println("3. the pulse is no longer running:", !t.IsRunning())

	// A pulse closed before its delay elapsed never fires: Close is the
	// way to cancel it.
	cancelled, err := triggers.NewPulse("welcome-mail", time.Hour, func() error {
		fmt.Println("never printed")
		return nil
	})
	if err != nil {
		return err
	}
	if err := cancelled.Close(); err != nil {
		return err
	}
	fmt.Println("4. the id was used again, by a pulse closed before firing:", !cancelled.IsRunning())
	return nil
}

// recurring creates recurring triggers: each calls its callback every
// period until closed, from outside or by the callback itself.
func recurring(triggers flam.ITriggerFactory) error {
	fmt.Println("\n== recurring")
	// buffered, so that a callback already under way when the trigger is
	// closed does not block on a channel nobody reads anymore
	ticks := make(chan int, 10)
	count := 0
	heartbeat, err := triggers.NewRecurring("heartbeat", 10*time.Millisecond, func() error {
		// A recurring trigger never calls its callback twice at once, so
		// the callback needs no lock for its own state. The ticks elapsing
		// while it runs are dropped, as by a ticker.
		count++
		ticks <- count
		return nil
	})
	if err != nil {
		return err
	}
	for range 3 {
		fmt.Println("1. heartbeat", <-ticks)
	}
	// Once Close returned, the trigger is not running, and a tick still
	// pending does not call the callback.
	if err := heartbeat.Close(); err != nil {
		return err
	}
	fmt.Println("2. heartbeat closed, running:", heartbeat.IsRunning())

	// A callback may close its own trigger, such as a poll ending once
	// the awaited state is reached. Close does not wait for the callback
	// under way, so it does not wait for itself.
	done := make(chan struct{})
	attempts := 0
	var poll flam.ITrigger
	ready := make(chan struct{})
	poll, err = triggers.NewRecurring("poll-export", 10*time.Millisecond, func() error {
		<-ready // poll is set once NewRecurring returned
		attempts++
		fmt.Println("3. polling the export, attempt", attempts)
		if attempts == 3 {
			fmt.Println("   the export is ready: the callback closes its trigger")
			close(done)
			return poll.Close()
		}
		return nil
	})
	if err != nil {
		return err
	}
	close(ready)
	<-done
	fmt.Println("4. poll-export running:", poll.IsRunning())
	return nil
}

// failures shows the error handlers, given after the callback: a trigger
// fires on a goroutine where nobody waits for its callback, so the
// handlers are the only way to learn that it failed. Without handlers,
// the failures are dropped.
func failures(triggers flam.ITriggerFactory) error {
	fmt.Println("\n== failures")
	reported := make(chan error)
	onError := func(err error) { reported <- err }

	calls := 0
	t, err := triggers.NewRecurring("report", 10*time.Millisecond, func() error {
		calls++
		if calls == 1 {
			// An error returned is passed, wrapped in a *flam.Error
			// wrapping trigger.ErrCallback, to the handlers.
			return errReport
		}
		// A panic is recovered, and reported as an error wrapping
		// trigger.ErrCallbackPanic, the value and stack of the panic in
		// its context.
		panic("nil report template")
	}, onError)
	if err != nil {
		return err
	}
	// A failure does not stop a recurring trigger: it fires again at the
	// next period, so both failures are reported.
	for range 2 {
		err := <-reported
		var flamErr *flam.Error
		errors.As(err, &flamErr)
		switch {
		case errors.Is(err, trigger.ErrCallbackPanic):
			fmt.Printf("1. panic reported: %v (id=%v, panic=%v, stack of %d bytes)\n", err,
				flamErr.Context()[trigger.ErrorFieldID], flamErr.Context()[trigger.ErrorFieldPanic],
				len(fmt.Sprint(flamErr.Context()[trigger.ErrorFieldStack])))
		case errors.Is(err, trigger.ErrCallback):
			// The error returned by the callback is in the chain too.
			fmt.Printf("1. error reported: %v (id=%v, is errReport: %v)\n", err,
				flamErr.Context()[trigger.ErrorFieldID], errors.Is(err, errReport))
		}
	}
	// Closing the trigger stops it; a failure reported meanwhile is
	// drained, so that the handler does not block.
	go func() {
		for err := range reported {
			_ = err
		}
	}()
	if err := t.Close(); err != nil {
		return err
	}
	fmt.Println("2. the failing trigger is closed")
	return nil
}

// creationErrors shows the checks of the creation methods, each failing
// with a *flam.Error wrapping a sentinel error of the trigger package,
// to be matched with errors.Is.
func creationErrors(triggers flam.ITriggerFactory) error {
	fmt.Println("\n== creation errors")
	noop := func() error { return nil }

	long, err := triggers.NewRecurring("nightly", time.Hour, noop)
	if err != nil {
		return err
	}
	defer func() { _ = long.Close() }()

	_, err = triggers.NewRecurring("nightly", time.Hour, noop)
	fmt.Println("1. id of a running trigger:", errors.Is(err, trigger.ErrDuplicateID), "-", err)

	_, err = triggers.NewPulse("instant", 0, noop)
	fmt.Println("2. delay of zero:", errors.Is(err, trigger.ErrInvalidDelay), "-", err)

	_, err = triggers.NewPulse("nothing", time.Second, nil)
	fmt.Println("3. nil callback:", errors.Is(err, trigger.ErrNilCallback), "-", err)

	_, err = triggers.NewPulse("", time.Second, noop)
	fmt.Println("4. empty id:", errors.Is(err, trigger.ErrInvalidID), "-", err)
	return nil
}
