package poller

import (
	"context"
	"testing"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// The test lives next to the package, unlike the other tests of flam,
// since an internal package cannot be imported from the tests directory.

var ts = time.Date(2026, 1, 2, 3, 4, 5, 6789, time.UTC)

func Test_Poller_Begin(t *testing.T) {
	t.Run("should run once at a time until closed", func(t *testing.T) {
		p := New(testutil.NewClock(ts), nil, "test", time.Second)
		//lint:ignore SA1012 a nil context, never done, is what is tested
		run, status := p.Begin(nil) //nolint:staticcheck // as above
		testutil.Equal(t, "status", status, Started)
		testutil.Equal(t, "IsRunning()", p.IsRunning(), true)

		other, status := p.Begin(context.Background())
		testutil.Equal(t, "status running", status, Running)
		testutil.Equal(t, "run running", other, (*Run)(nil))

		run.End()
		testutil.Equal(t, "IsRunning() ended", p.IsRunning(), false)
		testutil.Equal(t, "Ctx done", run.Ctx.Err(), context.Canceled)
		testutil.Equal(t, "Work done", run.Work.Err(), context.Canceled)
		testutil.Equal(t, "Base never done", run.Base.Err(), nil)

		p.Close()
		p.Close()
		closed, status := p.Begin(context.Background())
		testutil.Equal(t, "status closed", status, Closed)
		testutil.Equal(t, "run closed", closed, (*Run)(nil))
	})

	t.Run("should make the work context done once the stop timeout elapses after closed", func(t *testing.T) {
		clock := testutil.NewClock(ts)
		p := New(clock, nil, "test", 5*time.Second)
		run, _ := p.Begin(context.Background())
		defer run.End()

		p.Close()
		<-run.Ctx.Done()
		testutil.Eventually(t, "timer", 10*time.Second, func() bool { return clock.Timers() == 1 })
		testutil.Equal(t, "Work before the timeout", run.Work.Err(), nil)
		clock.Advance(5 * time.Second)
		<-run.Work.Done()
		testutil.Equal(t, "Base never done", run.Base.Err(), nil)
	})
}

func Test_Poller_Due(t *testing.T) {
	t.Run("should tell the cleanups due once per interval", func(t *testing.T) {
		clock := testutil.NewClock(ts)
		p := New(clock, nil, "test", 0)
		for _, c := range []struct {
			name    string
			advance time.Duration
			due     bool
		}{
			{"first", 0, true},
			{"within the interval", 59 * time.Second, false},
			{"interval elapsed", time.Second, true},
		} {
			t.Run(c.name, func(t *testing.T) {
				clock.Advance(c.advance)
				now, due := p.Due(time.Minute)
				testutil.Equal(t, "now", now, clock.Now().Truncate(time.Microsecond))
				testutil.Equal(t, "due", due, c.due)
			})
		}
	})
}

func Test_Poller_Log(t *testing.T) {
	t.Run("should log nothing without logger", func(t *testing.T) {
		p := New(testutil.NewClock(ts), nil, "test", 0)
		testutil.NotPanics(t, "Log()", func() { p.Log(flam.LogError, flam.NewError("boom")) })
	})
}
