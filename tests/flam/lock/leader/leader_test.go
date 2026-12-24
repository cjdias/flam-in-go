package leader

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/config"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/lock"
	"github.com/cjdias/flam-in-go/pkg/flam/lock/leader"
	"github.com/cjdias/flam-in-go/pkg/flam/lock/lockers"
	"github.com/cjdias/flam-in-go/pkg/flam/lock/lockers/memory"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// ttl is the ttl of the leadership locks of the tests.
const ttl = 3 * time.Second

var errBoom = errors.New("boom")

// newLocker returns a memory locker waiting 1s without jitter to try
// again, refreshing its locks on its own when autoRefresh, and the fake
// clock it reads.
func newLocker(t *testing.T, autoRefresh bool) (flam.ILocker, *testutil.Clock) {
	t.Helper()
	clock := testutil.NewClock(time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC))
	bundles := []flam.IBundle{config.NewBundle(), lock.NewBundle(), lockers.NewBundle()}
	bag := container.Bag{}
	testutil.NoError(t, bag.Set(lock.LockerConfigPath+".main", container.Bag{
		factory.ConfigFieldDriver:     memory.Driver,
		lock.ConfigFieldRetryInterval: "1s",
		lock.ConfigFieldRetryJitter:   "0s",
		lock.ConfigFieldAutoRefresh:   autoRefresh,
	}))
	app := testutil.NewApp()
	testutil.NoError(t, app.Provide(func() flam.IClock { return clock }))
	for _, b := range bundles {
		testutil.NoError(t, app.RegisterBundle(b))
	}
	testutil.NoError(t, app.Invoke(func(c flam.IConfig) error { return c.AddDefaults(bag) }))
	t.Cleanup(func() { _ = lock.NewBundle().(flam.IClosableBundle).Close(app) })
	var l flam.ILocker
	testutil.NoError(t, app.Invoke(func(f flam.ILockerFactory) (err error) {
		l, err = f.Get("main")
		return err
	}))
	return l, clock
}

// leading is a function of a leader process, telling the test the
// context of each of its runs, and leading until it is done, then
// returning nil, or the error of its context, or its cause, when ending
// is set.
type leading struct {
	started chan context.Context
	ending  func(ctx context.Context) error
}

func newLeading() *leading {
	return &leading{started: make(chan context.Context, 10), ending: func(context.Context) error { return nil }}
}

func (l *leading) run(ctx context.Context) error {
	l.started <- ctx
	<-ctx.Done()
	return l.ending(ctx)
}

// next returns the context of the next run, failing the test after 5s.
func (l *leading) next(t *testing.T) context.Context {
	t.Helper()
	select {
	case ctx := <-l.started:
		return ctx
	case <-time.After(5 * time.Second):
		t.Fatal("the function did not run")
		return nil
	}
}

// newProcess returns the process of the id leading for the key "leader"
// of the locker, failing the test on error.
func newProcess(t *testing.T, id string, l flam.ILocker, run func(context.Context) error) flam.ILeaderProcess {
	t.Helper()
	p, err := leader.NewProcess(id, l, "leader", ttl, run)
	testutil.NoError(t, err)
	testutil.Equal(t, "Id()", p.Id(), id)
	return p
}

// start runs the process in a goroutine of its own, returning the channel
// of the error it returns.
func start(ctx context.Context, p flam.IWatchdogProcess) <-chan error {
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx) }()
	return done
}

// result returns the error the process returned, failing the test after
// 5s.
func result(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("Run() did not return")
		return nil
	}
}

// waitTimers waits until the clock holds n timers.
func waitTimers(t *testing.T, clock *testutil.Clock, n int) {
	t.Helper()
	testutil.Eventually(t, fmt.Sprintf("%d timers", n), 5*time.Second, func() bool { return clock.Timers() == n })
}

// fence returns the fence of the context, failing the test without one.
func fence(t *testing.T, ctx context.Context) int64 {
	t.Helper()
	f, ok := leader.FenceOf(ctx)
	if !ok {
		t.Fatal("FenceOf() found no fence")
	}
	return f
}

// acquired is the answer of a gatedLocker to an Acquire call.
type acquired struct {
	lock flam.ILock
	err  error
}

// gatedLocker is a flam.ILocker whose Acquire calls wait for the test to
// answer them, through its answers channel, or for their context to be
// done.
type gatedLocker struct {
	flam.ILocker // nil, its other methods not being called
	answers      chan acquired
}

func newGatedLocker() *gatedLocker {
	return &gatedLocker{answers: make(chan acquired)}
}

func (l *gatedLocker) Acquire(ctx context.Context, _ string, _ time.Duration) (flam.ILock, error) {
	select {
	case a := <-l.answers:
		return a.lock, a.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// answer answers the next Acquire call, failing the test after 5s.
func (l *gatedLocker) answer(t *testing.T, a acquired) {
	t.Helper()
	select {
	case l.answers <- a:
	case <-time.After(5 * time.Second):
		t.Fatal("the process did not acquire")
	}
}

// waiting fails the test when the process calls Acquire, as it should be
// waiting on a timer of the clock, held as its only timer.
func (l *gatedLocker) waiting(t *testing.T, clock *testutil.Clock) {
	t.Helper()
	testutil.Equal(t, "Timers()", clock.Timers(), 1)
	select {
	case l.answers <- acquired{err: errBoom}:
		t.Fatal("the process acquires before its backoff elapsed")
	default:
	}
}

// heldLock is a flam.ILock never lost, held with the fence 1.
type heldLock struct {
	lost chan struct{}
}

func newHeldLock() *heldLock                                     { return &heldLock{lost: make(chan struct{})} }
func (h *heldLock) Key() string                                  { return "leader" }
func (h *heldLock) Token() string                                { return "token" }
func (h *heldLock) Fence() int64                                 { return 1 }
func (h *heldLock) Refresh(context.Context, time.Duration) error { return nil }
func (h *heldLock) Release(context.Context) error                { return nil }
func (h *heldLock) Lost() <-chan struct{}                        { return h.lost }

// logEntry is an entry signalled to a recordingLogger.
type logEntry struct {
	level   flam.LogLevel
	channel string
	message string
	ctx     []flam.IBag
}

// recordingLogger is a flam.ILogger recording the entries signalled to
// it.
type recordingLogger struct {
	flam.ILogger // nil, its other methods not being called
	entries      chan logEntry
}

func (l *recordingLogger) Signal(level flam.LogLevel, channel, message string, ctx ...flam.IBag) {
	l.entries <- logEntry{level: level, channel: channel, message: message, ctx: ctx}
}

// processErr returns the context of the errors of the process "p".
var processErr = map[string]any{leader.ErrorFieldID: "p", leader.ErrorFieldKey: "leader"}

func Test_Declarations(t *testing.T) {
	t.Run("should declare the error fields", func(t *testing.T) {
		testutil.Equal(t, "ErrorFieldID", leader.ErrorFieldID, "id")
		testutil.Equal(t, "ErrorFieldKey", leader.ErrorFieldKey, "key")
		testutil.Equal(t, "ErrorFieldOption", leader.ErrorFieldOption, "option")
	})

	t.Run("should declare the log channel, fields and backoff defaults", func(t *testing.T) {
		testutil.Equal(t, "LogChannel", leader.LogChannel, "flam.lock.leader")
		testutil.Equal(t, "LogFieldAttempt", leader.LogFieldAttempt, "attempt")
		testutil.Equal(t, "DefaultBackoff", leader.DefaultBackoff, 100*time.Millisecond)
		testutil.Equal(t, "DefaultMaxBackoff", leader.DefaultMaxBackoff, 10*time.Second)
	})

	t.Run("should declare the sentinels with their messages", func(t *testing.T) {
		for _, c := range []struct {
			sentinel error
			text     string
		}{
			{leader.ErrNilLocker, "nil leader locker"},
			{leader.ErrNilRun, "nil leader function"},
			{leader.ErrInvalidKey, "invalid leader key"},
			{leader.ErrInvalidTTL, "invalid leader ttl"},
			{leader.ErrRunning, "leader process running"},
			{leader.ErrInvalidOption, "invalid leader option"},
		} {
			testutil.Equal(t, "sentinel", c.sentinel.Error(), c.text)
		}
	})
}

func Test_NewProcess(t *testing.T) {
	t.Run("should fail with an invalid argument", func(t *testing.T) {
		l, _ := newLocker(t, true)
		run := newLeading().run
		for _, c := range []struct {
			name     string
			locker   flam.ILocker
			run      func(context.Context) error
			key      string
			ttl      time.Duration
			sentinel error
		}{
			{"nil locker", nil, run, "leader", ttl, leader.ErrNilLocker},
			{"nil function", l, nil, "leader", ttl, leader.ErrNilRun},
			{"empty key", l, run, "", ttl, leader.ErrInvalidKey},
			{"ttl under a millisecond", l, run, "leader", time.Millisecond - 1, leader.ErrInvalidTTL},
		} {
			t.Run(c.name, func(t *testing.T) {
				p, err := leader.NewProcess("p", c.locker, c.key, c.ttl, c.run)
				testutil.Error(t, err, c.sentinel, "unable to create leader process: "+c.sentinel.Error(),
					map[string]any{leader.ErrorFieldID: "p", leader.ErrorFieldKey: c.key})
				if p != nil {
					t.Errorf("NewProcess() = %v, want nil", p)
				}
			})
		}
	})

	t.Run("should fail with an invalid option", func(t *testing.T) {
		l, _ := newLocker(t, true)
		var clock *testutil.Clock
		var logger *recordingLogger
		for _, c := range []struct {
			name   string
			opt    leader.ProcessOption
			option string
		}{
			{"nil clock", leader.WithClock(clock), "clock"},
			{"nil logger", leader.WithLogger(logger), "logger"},
			{"zero backoff", leader.WithBackoff(0, time.Second), "backoff"},
			{"maximum under the backoff", leader.WithBackoff(time.Second, time.Second-1), "backoff"},
		} {
			t.Run(c.name, func(t *testing.T) {
				p, err := leader.NewProcess("p", l, "leader", ttl, newLeading().run, c.opt)
				testutil.Error(t, err, leader.ErrInvalidOption, "unable to create leader process: invalid leader option",
					map[string]any{leader.ErrorFieldID: "p", leader.ErrorFieldKey: "leader", leader.ErrorFieldOption: c.option})
				if p != nil {
					t.Errorf("NewProcess() = %v, want nil", p)
				}
			})
		}
	})

	t.Run("should skip the nil options", func(t *testing.T) {
		l, _ := newLocker(t, true)
		p, err := leader.NewProcess("p", l, "leader", ttl, newLeading().run, nil)
		testutil.NoError(t, err)
		testutil.Equal(t, "Id()", p.Id(), "p")
	})
}

func Test_FenceOf(t *testing.T) {
	t.Run("should find no fence in a nil context", func(t *testing.T) {
		var ctx context.Context
		f, ok := leader.FenceOf(ctx)
		testutil.Equal(t, "fence", f, int64(0))
		testutil.Equal(t, "ok", ok, false)
	})

	t.Run("should find no fence in a context outside of a leadership", func(t *testing.T) {
		f, ok := leader.FenceOf(context.Background())
		testutil.Equal(t, "fence", f, int64(0))
		testutil.Equal(t, "ok", ok, false)
	})
}

func Test_Process(t *testing.T) {
	t.Run("should lead alone, then fail over once closed", func(t *testing.T) {
		l, clock := newLocker(t, true)
		first, second := newLeading(), newLeading()
		p1 := newProcess(t, "p1", l, first.run)
		p2 := newProcess(t, "p2", l, second.run)
		if p1.IsRunning() || p1.IsLeader() {
			t.Fatal("the process runs or leads before Run")
		}

		done1 := start(context.Background(), p1)
		ctx1 := first.next(t)
		testutil.Equal(t, "fence", fence(t, ctx1), int64(1))
		testutil.Equal(t, "IsLeader()", p1.IsLeader(), true)
		testutil.Equal(t, "IsRunning()", p1.IsRunning(), true)

		done2 := start(context.Background(), p2)
		waitTimers(t, clock, 2) // the refresh of the lock of p1, the wait of p2
		testutil.Equal(t, "IsLeader()", p2.IsLeader(), false)
		testutil.Equal(t, "IsRunning()", p2.IsRunning(), true)
		for range 3 { // p1 keeps the leadership past its ttl
			clock.Advance(time.Second)
			waitTimers(t, clock, 2)
		}
		select {
		case <-second.started:
			t.Fatal("p2 leads along with p1")
		default:
		}

		testutil.NoError(t, p1.Close())
		testutil.NoError(t, p1.Close())
		testutil.NoError(t, result(t, done1))
		if ctx1.Err() == nil {
			t.Fatal("the context of the function of p1 is not done")
		}
		testutil.Equal(t, "IsLeader()", p1.IsLeader(), false)
		testutil.Equal(t, "IsRunning()", p1.IsRunning(), false)
		testutil.NoError(t, p1.Run(context.Background())) // returns at once once closed

		waitTimers(t, clock, 1) // the lock of p1 released
		clock.Advance(time.Second)
		ctx2 := second.next(t)
		testutil.Equal(t, "fence", fence(t, ctx2), int64(2))
		testutil.Equal(t, "IsLeader()", p2.IsLeader(), true)
		testutil.NoError(t, p2.Close())
		testutil.NoError(t, result(t, done2))
	})

	t.Run("should campaign again once the leadership is lost", func(t *testing.T) {
		l, clock := newLocker(t, false)
		leading := newLeading()
		p := newProcess(t, "p", l, leading.run)
		ctx, cancel := context.WithCancel(context.Background())
		done := start(ctx, p)

		first := leading.next(t)
		testutil.Equal(t, "fence", fence(t, first), int64(1))
		waitTimers(t, clock, 1)
		clock.Advance(ttl) // the lock is not refreshed
		second := leading.next(t)
		if first.Err() == nil {
			t.Fatal("the context of the lost leadership is not done")
		}
		testutil.Equal(t, "fence", fence(t, second), int64(2))
		testutil.Eventually(t, "the leadership", 5*time.Second, p.IsLeader)

		cancel()
		testutil.NoError(t, result(t, done))
		testutil.Equal(t, "IsLeader()", p.IsLeader(), false)
	})

	t.Run("should take a nil context as never done", func(t *testing.T) {
		l, _ := newLocker(t, true)
		leading := newLeading()
		p := newProcess(t, "p", l, leading.run)
		var ctx context.Context
		done := start(ctx, p)
		leading.next(t)
		testutil.NoError(t, p.Close())
		testutil.NoError(t, result(t, done))
	})

	t.Run("should return the error of the function, releasing the lock", func(t *testing.T) {
		l, _ := newLocker(t, true)
		p := newProcess(t, "p", l, func(ctx context.Context) error {
			if _, ok := leader.FenceOf(ctx); !ok {
				return errors.New("no fence")
			}
			return errBoom
		})
		err := p.Run(context.Background())
		if !errors.Is(err, errBoom) {
			t.Fatalf("Run() = %v, want errBoom", err)
		}
		testutil.Equal(t, "IsLeader()", p.IsLeader(), false)
		held, ok, err := l.TryAcquire(context.Background(), "leader", ttl)
		testutil.NoError(t, err)
		testutil.Equal(t, "ok", ok, true)
		testutil.Equal(t, "Fence()", held.Fence(), int64(2))
	})

	t.Run("should release the lock when the function panics", func(t *testing.T) {
		l, _ := newLocker(t, true)
		p := newProcess(t, "p", l, func(context.Context) error { panic(errBoom) })
		testutil.Panics(t, "Run()", func() { _ = p.Run(context.Background()) })
		testutil.Equal(t, "IsLeader()", p.IsLeader(), false)
		testutil.Equal(t, "IsRunning()", p.IsRunning(), false)
		_, ok, err := l.TryAcquire(context.Background(), "leader", ttl)
		testutil.NoError(t, err)
		testutil.Equal(t, "ok", ok, true)
	})

	t.Run("should fail when running already", func(t *testing.T) {
		l, _ := newLocker(t, true)
		leading := newLeading()
		p := newProcess(t, "p", l, leading.run)
		done := start(context.Background(), p)
		leading.next(t)
		err := p.Run(context.Background())
		testutil.Error(t, err, leader.ErrRunning, "unable to run leader process: leader process running", processErr)
		testutil.NoError(t, p.Close())
		testutil.NoError(t, result(t, done))
	})

	t.Run("should campaign again after the errors of the locker with a capped backoff", func(t *testing.T) {
		l := newGatedLocker()
		clock := testutil.NewClock(time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC))
		logger := &recordingLogger{entries: make(chan logEntry, 10)}
		leading := newLeading()
		p, err := leader.NewProcess("p", l, "leader", ttl, leading.run,
			leader.WithClock(clock), leader.WithLogger(logger), leader.WithBackoff(time.Second, 2*time.Second))
		testutil.NoError(t, err)
		done := start(context.Background(), p)

		for i, backoff := range []time.Duration{time.Second, 2 * time.Second, 2 * time.Second} {
			l.answer(t, acquired{err: errBoom})
			entry := <-logger.entries
			testutil.Equal(t, "level", entry.level, flam.LogWarning)
			testutil.Equal(t, "channel", entry.channel, leader.LogChannel)
			testutil.Equal(t, "message", entry.message, "boom")
			testutil.Equal(t, "ctx", entry.ctx, []flam.IBag{container.Bag{
				leader.ErrorFieldID: "p", leader.ErrorFieldKey: "leader", leader.LogFieldAttempt: i + 1,
			}})
			waitTimers(t, clock, 1)
			clock.Advance(backoff - time.Millisecond)
			l.waiting(t, clock)
			clock.Advance(time.Millisecond)
		}
		l.answer(t, acquired{lock: newHeldLock()})
		testutil.Equal(t, "fence", fence(t, leading.next(t)), int64(1))
		testutil.Equal(t, "IsLeader()", p.IsLeader(), true)

		testutil.NoError(t, p.Close())
		testutil.NoError(t, result(t, done))
	})

	t.Run("should wait for its backoff on the system clock without a clock", func(t *testing.T) {
		l := newGatedLocker()
		leading := newLeading()
		p, err := leader.NewProcess("p", l, "leader", ttl, leading.run,
			leader.WithBackoff(time.Millisecond, time.Millisecond))
		testutil.NoError(t, err)
		done := start(context.Background(), p)

		l.answer(t, acquired{err: errBoom})
		l.answer(t, acquired{lock: newHeldLock()}) // once the backoff elapsed
		testutil.Equal(t, "fence", fence(t, leading.next(t)), int64(1))

		testutil.NoError(t, p.Close())
		testutil.NoError(t, result(t, done))
	})

	t.Run("should stop waiting for its backoff once closed", func(t *testing.T) {
		l := newGatedLocker()
		clock := testutil.NewClock(time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC))
		p, err := leader.NewProcess("p", l, "leader", ttl, newLeading().run, leader.WithClock(clock))
		testutil.NoError(t, err)
		done := start(context.Background(), p)
		l.answer(t, acquired{err: errBoom})
		waitTimers(t, clock, 1)
		testutil.NoError(t, p.Close())
		testutil.NoError(t, result(t, done))
		testutil.Equal(t, "IsRunning()", p.IsRunning(), false)
	})

	t.Run("should wait for its backoff once the function gave the leadership up", func(t *testing.T) {
		l := newGatedLocker()
		clock := testutil.NewClock(time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC))
		runs := make(chan struct{}, 10)
		p, err := leader.NewProcess("p", l, "leader", ttl, func(context.Context) error {
			runs <- struct{}{}
			return nil
		}, leader.WithClock(clock), leader.WithBackoff(time.Second, 2*time.Second))
		testutil.NoError(t, err)
		done := start(context.Background(), p)

		for range 2 { // the base backoff, not doubled, every time
			l.answer(t, acquired{lock: newHeldLock()})
			<-runs
			waitTimers(t, clock, 1)
			clock.Advance(time.Second - time.Millisecond)
			l.waiting(t, clock)
			clock.Advance(time.Millisecond)
		}
		l.answer(t, acquired{lock: newHeldLock()})
		<-runs
		testutil.NoError(t, p.Close())
		testutil.NoError(t, result(t, done))
	})

	t.Run("should return the error of a closed locker", func(t *testing.T) {
		l, _ := newLocker(t, true)
		testutil.NoError(t, l.Close())
		p := newProcess(t, "p", l, newLeading().run)
		err := p.Run(context.Background())
		testutil.Error(t, err, lock.ErrClosed, "unable to acquire lock: locker closed",
			map[string]any{lock.ErrorFieldID: "main", lock.ErrorFieldKey: "leader"})
		testutil.Equal(t, "IsRunning()", p.IsRunning(), false)
	})
}

func Test_Process_ContextError(t *testing.T) {
	endings := []struct {
		name   string
		ending func(context.Context) error
	}{
		{"ending with the context error", func(ctx context.Context) error { return ctx.Err() }},
		{"ending with the context cause", context.Cause},
		{"ending with the wrapped context error", func(ctx context.Context) error { return fmt.Errorf("leading: %w", ctx.Err()) }},
	}

	t.Run("should campaign again once the leadership is lost", func(t *testing.T) {
		for _, e := range endings {
			t.Run(e.name, func(t *testing.T) {
				l, clock := newLocker(t, false)
				leading := newLeading()
				leading.ending = e.ending
				p := newProcess(t, "p", l, leading.run)
				done := start(context.Background(), p)

				first := leading.next(t)
				waitTimers(t, clock, 1)
				clock.Advance(ttl) // the lock is not refreshed
				second := leading.next(t)
				if first.Err() == nil {
					t.Fatal("the context of the lost leadership is not done")
				}
				testutil.Equal(t, "fence", fence(t, second), int64(2))
				select {
				case err := <-done:
					t.Fatalf("Run() = %v once the leadership is lost", err)
				default:
				}

				testutil.NoError(t, p.Close())
				testutil.NoError(t, result(t, done))
			})
		}
	})

	t.Run("should return nil once closed", func(t *testing.T) {
		for _, e := range endings {
			t.Run(e.name, func(t *testing.T) {
				l, _ := newLocker(t, true)
				leading := newLeading()
				leading.ending = e.ending
				p := newProcess(t, "p", l, leading.run)
				done := start(context.Background(), p)
				leading.next(t)
				testutil.NoError(t, p.Close())
				testutil.NoError(t, result(t, done))
			})
		}
	})

	t.Run("should return nil once the context of Run is done", func(t *testing.T) {
		for _, e := range endings {
			t.Run(e.name, func(t *testing.T) {
				l, _ := newLocker(t, true)
				leading := newLeading()
				leading.ending = e.ending
				p := newProcess(t, "p", l, leading.run)
				ctx, cancel := context.WithCancelCause(context.Background())
				done := start(ctx, p)
				leading.next(t)
				cancel(errBoom)
				testutil.NoError(t, result(t, done))
				testutil.Equal(t, "IsRunning()", p.IsRunning(), false)
			})
		}
	})

	t.Run("should return an error of the function other than that of its context", func(t *testing.T) {
		l, _ := newLocker(t, true)
		leading := newLeading()
		leading.ending = func(context.Context) error { return errBoom }
		p := newProcess(t, "p", l, leading.run)
		done := start(context.Background(), p)
		leading.next(t)
		testutil.NoError(t, p.Close())
		if err := result(t, done); !errors.Is(err, errBoom) {
			t.Fatalf("Run() = %v, want errBoom", err)
		}
	})
}
