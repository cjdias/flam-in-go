package scheduler

import (
	"context"
	"errors"
	"maps"
	"runtime/debug"
	"slices"
	"sync"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/value"
)

// schedulerConfig is what a scheduler is created from.
type schedulerConfig struct {
	jobs     []*job
	triggers flam.ICronTriggerFactory
	clock    flam.IClock
	logger   flam.ILogger // nil for no logging
	channel  string
}

// scheduler is the [flam.IWatchdogProcess] running the jobs: its Run
// method creates a cron trigger per active job, calling the job at each
// time matched by its schedule, until its context is done or it is
// closed.
type scheduler struct {
	schedulerConfig

	// mu guards the state of the scheduler: closed, set by Close, which
	// also closes closeCh, and the run under way, if any, with the done
	// channel closed once it ended, and the failures of the last runs of
	// the jobs, by job id.
	mu       sync.Mutex
	closed   bool
	closeCh  chan struct{}
	running  bool
	done     chan struct{}
	failures map[string]error

	// gate is read locked by each run of a job, and write locked by the
	// stop of the run of the scheduler, once the context of the jobs is
	// cancelled, to wait for the runs under way.
	gate sync.RWMutex
}

// compile time check that *scheduler implements IWatchdogProcess
var _ flam.IWatchdogProcess = (*scheduler)(nil)

// newScheduler returns a scheduler, not running.
func newScheduler(
	config schedulerConfig,
) *scheduler {
	return &scheduler{
		schedulerConfig: config,
		closeCh:         make(chan struct{}),
	}
}

// Close stops the scheduler: a run under way, if any, stops creating
// runs of the jobs, cancels the context of the runs under way and waits
// for them, Close returning once it ended. It returns nil, and calling it
// again is a no-op.
func (s *scheduler) Close() error {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.closeCh)
	}
	done := s.done
	s.mu.Unlock()

	if done != nil {
		<-done
	}
	return nil
}

func (s *scheduler) Id() string {
	return ProcessId
}

// Run schedules the active jobs, and runs each at the times matched by
// its schedule until the context is done or the scheduler is closed,
// then stops, as Close tells, returning the failures of the jobs whose
// last run failed, joined in job id order, so that they are not
// lost without logger, a run ended by the stop not counting. It fails
// when a run is under way, once the scheduler is closed, and when the
// trigger of a job cannot be created. A nil context never ends.
func (s *scheduler) Run(
	ctx context.Context,
) error {
	if ctx == nil {
		ctx = context.Background()
	}

	s.mu.Lock()
	switch {
	case s.closed:
		s.mu.Unlock()
		return newErrClosed(schedulerRunMessage, ProcessId)
	case s.running:
		s.mu.Unlock()
		return newErrRunning(schedulerRunMessage, ProcessId)
	}
	s.running = true
	s.done = make(chan struct{})
	s.failures = map[string]error{}
	s.mu.Unlock()

	runCtx, cancel := context.WithCancel(ctx)
	triggers, err := s.schedule(runCtx)
	if err == nil {
		select {
		case <-ctx.Done():
		case <-s.closeCh:
		}
	}
	return errors.Join(append([]error{err}, s.stop(cancel, triggers)...)...)
}

func (s *scheduler) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.running
}

// schedule creates the trigger of each active job, returning them, along
// with the error of the first one that cannot be created.
func (s *scheduler) schedule(
	ctx context.Context,
) ([]flam.ICronTrigger, error) {
	var triggers []flam.ICronTrigger
	for _, j := range s.jobs {
		if !j.active {
			continue
		}
		t, err := s.triggers.NewCron(TriggerIdPrefix+j.id, j.schedule, s.callback(ctx, j))
		if err != nil {
			return triggers, newErrSchedule(schedulerRunMessage, j.id, err)
		}
		triggers = append(triggers, t)
	}
	return triggers, nil
}

// stop closes the triggers, so that no run of a job starts, cancels the
// context of the runs under way, waits for them, and ends the run,
// returning the failures of the last runs of the jobs, in job id order.
func (s *scheduler) stop(
	cancel context.CancelFunc,
	triggers []flam.ICronTrigger,
) []error {
	for _, t := range triggers {
		_ = t.Close() // always nil
	}
	cancel()
	s.gate.Lock() // waits for the runs under way
	defer s.gate.Unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	s.running = false
	close(s.done)
	s.done = nil
	var errs []error
	for _, id := range slices.Sorted(maps.Keys(s.failures)) {
		if err := s.failures[id]; err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// callback returns the callback of the trigger of the job, running it
// with the context, unless the context is done, as the scheduler stops,
// and keeping the failure of the run, or clearing the one of the previous
// run, unless the run was skipped, or ended by the stop.
func (s *scheduler) callback(
	ctx context.Context,
	j *job,
) flam.TriggerCallback {
	return func() error {
		s.gate.RLock()
		defer s.gate.RUnlock()

		if ctx.Err() != nil {
			return nil
		}
		ran, err := s.runJob(ctx, j)
		if ran && ctx.Err() == nil {
			s.mu.Lock()
			s.failures[j.id] = err
			s.mu.Unlock()
		}
		return nil
	}
}

// runJob runs the job once, holding its lock when a singleton, the lock
// being acquired from its locker, or the run skipped when another holds
// it, and the context of the run cancelled when the lock is lost, signals
// the run to the logger, and returns whether the job was not skipped,
// along with its failures joined.
func (s *scheduler) runJob(
	ctx context.Context,
	j *job,
) (ran bool, err error) {
	jobCtx := ctx
	if j.locker != nil {
		lock, acquired, lockErr := j.locker.TryAcquire(ctx, j.lockKey, j.lockTTL)
		switch {
		case lockErr != nil:
			return true, s.fail(j, container.Bag{}, newErrLock(schedulerJobMessage, j.id, lockErr))
		case !acquired:
			s.signal(flam.LogDebug, schedulerSkippedMessage, j, container.Bag{})
			return false, nil
		}
		defer func() {
			if releaseErr := lock.Release(context.WithoutCancel(ctx)); releaseErr != nil {
				err = errors.Join(err, s.fail(j, container.Bag{}, newErrLock(schedulerJobMessage, j.id, releaseErr)))
			}
		}()
		var unwatch func()
		jobCtx, unwatch = watchLock(ctx, j, lock)
		defer unwatch()
	}

	s.signal(flam.LogInfo, schedulerStartedMessage, j, container.Bag{})
	start := s.clock.Now()
	err = s.call(jobCtx, j)
	if cause := context.Cause(jobCtx); errors.Is(cause, ErrLockLost) {
		err = newErrLockLost(schedulerJobMessage, j.id, err)
	}
	ctxBag := container.Bag{ContextFieldDuration: s.clock.Since(start)}
	if err != nil {
		return true, s.fail(j, ctxBag, err)
	}
	s.signal(flam.LogInfo, schedulerDoneMessage, j, ctxBag)
	return true, nil
}

// fail signals the failure of the job to the logger, if any, with the
// context, and returns it.
func (s *scheduler) fail(
	j *job,
	ctx container.Bag,
	err error,
) error {
	ctx[ContextFieldError] = err
	s.signal(flam.LogError, schedulerFailedMessage, j, ctx)
	return err
}

// call runs the job on a goroutine of its own, so that neither a panic
// nor a runtime.Goexit ends the trigger goroutine, with a context
// cancelled once its timeout elapses, and returns its failure, or nil. A
// nil error held by a non-nil error interface is not a failure.
func (s *scheduler) call(
	ctx context.Context,
	j *job,
) (err error) {
	jobCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	var timer flam.ITimer
	if j.timeout > 0 {
		cause := newErrTimeout(schedulerJobMessage, j.id, j.timeout, nil)
		timer = s.clock.AfterFunc(j.timeout, func() { cancel(cause) })
	}

	done := make(chan struct{})
	go func() {
		defer close(done)

		returned := false
		defer func() {
			r := recover()
			switch {
			case r != nil:
				err = newErrPanic(schedulerJobMessage, j.id, r, debug.Stack())
			case !returned:
				err = newErrExit(schedulerJobMessage, j.id)
			}
		}()

		result := j.job.Run(jobCtx)
		returned = true
		if !value.IsNil(result) {
			err = newErrJob(schedulerJobMessage, j.id, result)
		}
	}()
	<-done

	// a timer that cannot be stopped has fired, or is firing
	if timer != nil && !timer.Stop() {
		err = newErrTimeout(schedulerJobMessage, j.id, j.timeout, err)
	}
	return err
}

// watchLock returns a context derived from ctx, cancelled with the cause
// wrapping ErrLockLost once the lock of the job is lost, as another
// instance may then run the job, and the function releasing it, which
// stops watching the lock, so that releasing the lock does not cancel it.
func watchLock(
	ctx context.Context,
	j *job,
	lock flam.ILock,
) (context.Context, func()) {
	lockCtx, cancel := context.WithCancelCause(ctx)
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-lock.Lost():
			cancel(newErrLockLost(schedulerJobMessage, j.id, nil))
		case <-done:
		}
	}()
	return lockCtx, func() {
		close(done)
		<-stopped
		cancel(nil)
	}
}

// signal signals the message about the job to the logger, if any, at the
// level on the channel, with the job id added to the context.
func (s *scheduler) signal(
	level flam.LogLevel,
	message string,
	j *job,
	ctx container.Bag,
) {
	if s.logger == nil {
		return
	}
	ctx[ContextFieldJob] = j.id
	s.logger.Signal(level, s.channel, message, ctx)
}

// Messages of the errors of the scheduler and of the jobs, and signalled
// to the logger.
const (
	schedulerRunMessage     = "unable to run scheduler"
	schedulerJobMessage     = "unable to run scheduled job"
	schedulerStartedMessage = "scheduled job started"
	schedulerDoneMessage    = "scheduled job done"
	schedulerFailedMessage  = "scheduled job failed"
	schedulerSkippedMessage = "scheduled job skipped"
)
