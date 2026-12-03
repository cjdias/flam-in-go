// Package signals holds the listening to the shutdown signals shared by
// the flam packages ending their run on one, such as the command runner
// and the watchdog kennel.
package signals

import (
	"os"
	"os/signal"
	"syscall"
)

// Handler handles the first signal received: next receives the following
// ones, done is closed once the listening is stopped by the function
// returned from [Notify], and unlisten stops listening to the signals, so
// that the next one ends the program as usual.
type Handler func(next <-chan os.Signal, done <-chan struct{}, unlisten func())

// Listened returns the shutdown signals, the interrupt and SIGTERM, but
// those the program started ignoring, as listening to a signal stops
// ignoring it.
func Listened() []os.Signal {
	var listened []os.Signal
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		if !signal.Ignored(sig) {
			listened = append(listened, sig)
		}
	}
	return listened
}

// Notify listens to the [Listened] signals, when enabled and there are
// some, running the handler in a goroutine on the first one received, and
// returns the function stopping the listening, closing the done channel
// of the handler, and waiting for it to return. It returns a no-op
// function otherwise.
func Notify(
	enabled bool,
	handler Handler,
) func() {
	listened := Listened()
	if !enabled || len(listened) == 0 {
		return func() {}
	}

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, listened...)
	unlisten := func() { signal.Stop(sigs) }
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-sigs:
			handler(sigs, done, unlisten)
		case <-done:
		}
	}()
	return func() {
		unlisten()
		close(done)
		<-stopped
	}
}
