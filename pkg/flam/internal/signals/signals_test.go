package signals

import (
	"os"
	"os/signal"
	"slices"
	"syscall"
	"testing"
	"time"
)

// The test lives next to the package, unlike the other tests of flam,
// since an internal package cannot be imported from the tests directory.

func Test_Listened(t *testing.T) {
	t.Run("should listen to the interrupt and SIGTERM", func(t *testing.T) {
		if got, want := Listened(), []os.Signal{os.Interrupt, syscall.SIGTERM}; !slices.Equal(got, want) {
			t.Fatalf("Listened() = %v, want %v", got, want)
		}
	})

	t.Run("should not listen to the signals the program ignores", func(t *testing.T) {
		signal.Ignore(syscall.SIGTERM)
		defer func() {
			// listening to the signal, then stopping, restores its default
			// handling.
			restore := make(chan os.Signal, 1)
			signal.Notify(restore, syscall.SIGTERM)
			signal.Stop(restore)
		}()
		if got, want := Listened(), []os.Signal{os.Interrupt}; !slices.Equal(got, want) {
			t.Fatalf("Listened() = %v, want %v", got, want)
		}
	})
}

func Test_Notify(t *testing.T) {
	t.Run("should not listen when disabled", func(t *testing.T) {
		Notify(false, func(<-chan os.Signal, <-chan struct{}, func()) { t.Error("handler called") })()
	})

	t.Run("should not listen when every signal is ignored", func(t *testing.T) {
		signal.Ignore(syscall.SIGINT, syscall.SIGTERM)
		defer func() {
			restore := make(chan os.Signal, 1)
			signal.Notify(restore, syscall.SIGINT, syscall.SIGTERM)
			signal.Stop(restore)
		}()
		Notify(true, func(<-chan os.Signal, <-chan struct{}, func()) { t.Error("handler called") })()
	})

	t.Run("should run the handler on the first signal until stopped", func(t *testing.T) {
		handled := make(chan struct{})
		var next int
		stop := Notify(true, func(sigs <-chan os.Signal, done <-chan struct{}, unlisten func()) {
			close(handled)
			select {
			case <-sigs:
				next++
			case <-time.After(5 * time.Second):
				t.Error("second signal not received")
			}
			unlisten()
			<-done
		})
		if err := syscall.Kill(syscall.Getpid(), syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		<-handled
		if err := syscall.Kill(syscall.Getpid(), syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
		stop()
		if next != 1 {
			t.Fatalf("next signals = %d, want 1", next)
		}
	})

	t.Run("should stop without signal", func(t *testing.T) {
		Notify(true, func(<-chan os.Signal, <-chan struct{}, func()) { t.Error("handler called") })()
	})
}
