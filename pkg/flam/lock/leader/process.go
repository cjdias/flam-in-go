package leader

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/backoff"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/value"
	"github.com/cjdias/flam-in-go/pkg/flam/lock"
)

// NewProcess returns the [flam.ILeaderProcess] of the id campaigning for
// the lock of the key of the locker, acquired for the ttl, and running the
// function while it holds it, as the leader.
//
// Its Run campaigns, waiting for the lock with the Acquire method of the
// locker, then runs the function with a context cancelled once the lock is
// lost, the context of Run is done or the process is closed, holding the
// fence of the lock, read with [FenceOf]. Once the function returns, the
// process releases the lock, ignoring the error of the release, as the
// lock expires anyway, then campaigns again, unless the function returned
// an error, which Run then returns, or the context of Run is done or the
// process is closed, Run then returning nil. The error of the context of
// the function once it is done, as returned by a function ending with
// <-ctx.Done() and return ctx.Err(), matching it or its cause with
// [errors.Is], is not an error of the function but the normal end of its
// leadership: the process campaigns again once the lock is lost, and Run
// returns nil once its context is done or the process is closed. A
// function returning nil before its context is done gives the leadership
// up, the process campaigning again once the base delay of its backoff
// elapsed, so that it usually blocks until its context is done.
//
// An error of the locker, as when its backend cannot be reached, does not
// end Run, as the kennel only runs again a process that panicked: it is
// logged on LogChannel, with the logger of [WithLogger], and the process
// campaigns again after a backoff, doubling from its base delay at each
// error in a row up to its maximum, as set by [WithBackoff], until the
// context of Run is done or the process is closed. Run only returns the
// error of a closed locker, wrapping
// [github.com/cjdias/flam-in-go/pkg/flam/lock.ErrClosed], as it never
// acquires again.
//
// Run fails with ErrRunning when the process runs already, and returns at
// once once the process is closed. A panic of the function releases the
// lock and goes through Run, so that the kennel runs it again. Closing the
// process does not close the locker, which its factory owns.
//
// NewProcess fails with ErrNilLocker, ErrNilRun, ErrInvalidKey for an
// empty key, ErrInvalidTTL for a ttl shorter than 1ms or ErrInvalidOption
// for an invalid option, holding the id and the key, nil options being
// skipped.
func NewProcess(
	id string,
	locker flam.ILocker,
	key string,
	ttl time.Duration,
	run func(ctx context.Context) error,
	opts ...ProcessOption,
) (flam.ILeaderProcess, error) {
	switch {
	case locker == nil:
		return nil, newErrNilLocker(processNewMessage, id, key)
	case run == nil:
		return nil, newErrNilRun(processNewMessage, id, key)
	case key == "":
		return nil, newErrInvalidKey(processNewMessage, id, key)
	case ttl < time.Millisecond:
		return nil, newErrInvalidTTL(processNewMessage, id, key)
	}
	o := processOptions{backoff: DefaultBackoff, maxBackoff: DefaultMaxBackoff}
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	if o.invalidOption != "" {
		return nil, newErrInvalidOption(processNewMessage, id, key, o.invalidOption)
	}
	return &process{
		id:      id,
		locker:  locker,
		key:     key,
		ttl:     ttl,
		run:     run,
		options: o,
		stop:    make(chan struct{}),
	}, nil
}

// ProcessOption configures a process of [NewProcess], which fails with an
// error wrapping ErrInvalidOption for an invalid value.
type ProcessOption func(o *processOptions)

// WithClock makes the process wait its backoff on the clock, which must
// not be nil, instead of the system clock.
func WithClock(
	clock flam.IClock,
) ProcessOption {
	return func(o *processOptions) {
		if value.IsNil(clock) {
			o.invalid(processOptionClock)
			return
		}
		o.clock = clock
	}
}

// WithLogger makes the process log the errors of the locker it campaigns
// again after, at the warning level on LogChannel, with the logger, which
// must not be nil.
func WithLogger(
	logger flam.ILogger,
) ProcessOption {
	return func(o *processOptions) {
		if value.IsNil(logger) {
			o.invalid(processOptionLogger)
			return
		}
		o.logger = logger
	}
}

// WithBackoff sets the base delay, which must be positive, the process
// waits before campaigning again after an error of the locker, or after
// its function gave the leadership up, doubled at each error in a row up
// to the maximum, which must not be shorter than the base, instead of
// [DefaultBackoff] and [DefaultMaxBackoff].
func WithBackoff(
	base time.Duration,
	maximum time.Duration,
) ProcessOption {
	return func(o *processOptions) {
		if base <= 0 || maximum < base {
			o.invalid(processOptionBackoff)
			return
		}
		o.backoff, o.maxBackoff = base, maximum
	}
}

// FenceOf returns the fencing token of the lock of the leadership the
// context is of, as given to the function of a process of [NewProcess],
// and false for any other context.
func FenceOf(
	ctx context.Context,
) (int64, bool) {
	if ctx == nil {
		return 0, false
	}
	fence, ok := ctx.Value(fenceKey{}).(int64)
	return fence, ok
}

// process is the [flam.ILeaderProcess] returned by [NewProcess].
type process struct {
	id     string
	locker flam.ILocker
	key    string
	ttl    time.Duration
	run    func(ctx context.Context) error

	options processOptions
	stop    chan struct{}
	mu      sync.Mutex // guards the fields below
	running bool
	closed  bool
	leader  bool
}

func (p *process) Id() string {
	return p.id
}

func (p *process) IsRunning() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

func (p *process) IsLeader() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.leader
}

// Run campaigns for the lock and runs the function while it holds it,
// until the context is done, the process is closed, the function fails or
// the locker is closed, campaigning again after a backoff on the other
// errors of the locker. A nil context never ends.
func (p *process) Run(
	ctx context.Context,
) error {
	if ctx == nil {
		ctx = context.Background()
	}

	p.mu.Lock()
	switch {
	case p.closed:
		p.mu.Unlock()
		return nil
	case p.running:
		p.mu.Unlock()
		return newErrRunning(processRunMessage, p.id, p.key)
	}
	p.running = true
	p.mu.Unlock()
	defer p.setRunning(false)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-p.stop:
			cancel()
		case <-ctx.Done():
		}
	}()

	failures := 0
	for {
		held, err := p.locker.Acquire(ctx, p.key, p.ttl)
		switch {
		case err != nil && ctx.Err() != nil:
			return nil
		case errors.Is(err, lock.ErrClosed):
			return err
		case err != nil:
			failures++
			p.log(err, failures)
			if !p.wait(ctx, backoff.Delay(p.options.backoff, p.options.maxBackoff, failures)) {
				return nil
			}
			continue
		}
		failures = 0
		gaveUp, err := p.lead(ctx, held)
		if err != nil {
			return err
		}
		if gaveUp && !p.wait(ctx, p.options.backoff) {
			return nil
		}
	}
}

// Close stops the process, making a Run under way cancel the context of
// the function, release the lock and return, and the later ones return at
// once. It does not wait for the function to return.
func (p *process) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.closed = true
		close(p.stop)
	}
	return nil
}

// Messages of the errors returned by NewProcess and Run.
const (
	processNewMessage = "unable to create leader process"
	processRunMessage = "unable to run leader process"
)

// fenceKey is the key of the fence in the context of the function.
type fenceKey struct{}

// processOptions are the options of a process, set by its ProcessOption
// values.
type processOptions struct {
	clock      flam.IClock  // nil for the system clock
	logger     flam.ILogger // nil without logger
	backoff    time.Duration
	maxBackoff time.Duration

	invalidOption string // the name of the first invalid option, if any
}

// Names of the options, held by the ErrorFieldOption field of their
// errors.
const (
	processOptionClock   = "clock"
	processOptionLogger  = "logger"
	processOptionBackoff = "backoff"
)

// invalid records the option as invalid, unless an other one is already.
func (o *processOptions) invalid(
	option string,
) {
	if o.invalidOption == "" {
		o.invalidOption = option
	}
}

// lead runs the function while the lock is held, then releases it,
// returning the error of the function, or nil when it is the error of its
// context once done, the end of the leadership, along with whether the
// function gave the leadership up, returning nil before its context was
// done.
func (p *process) lead(
	ctx context.Context,
	held flam.ILock,
) (bool, error) {
	p.setLeader(true)
	runCtx, cancel := context.WithCancel(context.WithValue(ctx, fenceKey{}, held.Fence()))
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		select {
		case <-held.Lost():
			p.setLeader(false)
			cancel()
		case <-runCtx.Done():
		}
	}()
	defer func() {
		p.setLeader(false)
		cancel()
		<-watched
		_ = held.Release(context.WithoutCancel(ctx))
	}()
	err := p.run(runCtx)
	switch {
	case err == nil:
		return runCtx.Err() == nil, nil
	case runCtx.Err() != nil &&
		(errors.Is(err, runCtx.Err()) || errors.Is(err, context.Cause(runCtx))):
		return false, nil
	}
	return false, err
}

// wait waits for the delay, on the clock of the process, reporting false,
// at once, when the context is done first.
func (p *process) wait(
	ctx context.Context,
	delay time.Duration,
) bool {
	var c <-chan time.Time
	if p.options.clock != nil {
		timer := p.options.clock.NewTimer(delay)
		defer timer.Stop()
		c = timer.C()
	} else {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		c = timer.C
	}
	select {
	case <-ctx.Done():
		return false
	case <-c:
		return true
	}
}

// log logs the error of the locker, failing for the attempt-th time in a
// row, at the warning level on LogChannel, when the process has a logger.
func (p *process) log(
	err error,
	attempt int,
) {
	if p.options.logger == nil {
		return
	}
	p.options.logger.Signal(flam.LogWarning, LogChannel, err.Error(), container.Bag{
		ErrorFieldID:    p.id,
		ErrorFieldKey:   p.key,
		LogFieldAttempt: attempt,
	})
}

// setRunning sets whether Run is under way.
func (p *process) setRunning(
	running bool,
) {
	p.mu.Lock()
	p.running = running
	p.mu.Unlock()
}

// setLeader sets whether the process holds the leadership.
func (p *process) setLeader(
	leader bool,
) {
	p.mu.Lock()
	p.leader = leader
	p.mu.Unlock()
}
