package scheduler

import (
	"context"
	"errors"
	"maps"
	"runtime/debug"
	"slices"
	"strings"
	"sync"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/value"
)

// schedulerConfig is what a scheduler is created from.
type schedulerConfig struct {
	jobs     []*job
	config   flam.IConfig
	lockers  flam.ILockerFactory // nil without lock feature
	triggers flam.ICronTriggerFactory
	clock    flam.IClock
	logger   flam.ILogger // nil for no logging
	channel  string
	observe  bool // reconfigures the jobs on the changes of their configuration
}

// scheduler is the [flam.IScheduler] running the jobs: its Run method
// creates a cron trigger per active job, calling the job at each time
// matched by its schedule, until its context is done or it is closed,
// the trigger of a job being replaced when the job is reconfigured.
type scheduler struct {
	schedulerConfig

	// entries holds the entry of each job, in job id order, and byId the
	// same entries by job id. Both are set once.
	entries []*entry
	byId    map[string]*entry

	// mu guards the state of the scheduler: closed, set by Close, which
	// also closes closeCh, the run under way, if any, with the context of
	// its jobs, runCtx, and the done channel closed once it ended, the
	// failures of the last runs of the jobs, by job id, and the job and
	// trigger of each entry.
	mu       sync.Mutex
	closed   bool
	closeCh  chan struct{}
	running  bool
	runCtx   context.Context
	done     chan struct{}
	failures map[string]error

	// gate is read locked by each run of a job, and write locked by the
	// stop of the run of the scheduler, once the context of the jobs is
	// cancelled, to wait for the runs under way.
	gate sync.RWMutex
}

// entry is a job of the scheduler, with the trigger running it.
type entry struct {
	id string

	// job is the current configuration of the job, replaced, never
	// changed, when the job is reconfigured, and configured the last one
	// read from the configuration, guarded by the mutex of the scheduler.
	job        *job
	configured *job

	// trigger is the trigger of the job, while the scheduler runs and the
	// job is active, nil otherwise, guarded by the mutex of the scheduler.
	trigger flam.ICronTrigger

	// busy is held by a run of the job, so that a run of the trigger
	// replacing another never overlaps a run of the replaced one.
	busy sync.Mutex
}

// compile time check that *scheduler implements IScheduler
var _ flam.IScheduler = (*scheduler)(nil)

// newScheduler returns a scheduler, not running.
func newScheduler(
	config schedulerConfig,
) *scheduler {
	s := &scheduler{
		schedulerConfig: config,
		byId:            map[string]*entry{},
		closeCh:         make(chan struct{}),
	}
	for _, j := range config.jobs {
		e := &entry{id: j.id, job: j, configured: j}
		s.entries = append(s.entries, e)
		s.byId[j.id] = e
	}
	slices.SortFunc(s.entries, func(a, b *entry) int { return strings.Compare(a.id, b.id) })
	return s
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
// observing the configuration of the jobs when set to, then stops, as
// Close tells, returning the failures of the jobs whose last run failed,
// joined in job id order, so that they are not lost without logger, a run
// ended by the stop not counting. It fails when a run is under way, once
// the scheduler is closed, when the trigger of a job cannot be created,
// and when the configuration cannot be observed. A nil context never
// ends.
func (s *scheduler) Run(
	ctx context.Context,
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithCancel(ctx)

	s.mu.Lock()
	switch {
	case s.closed:
		s.mu.Unlock()
		cancel()
		return newErrClosed(schedulerRunMessage, ProcessId)
	case s.running:
		s.mu.Unlock()
		cancel()
		return newErrRunning(schedulerRunMessage, ProcessId)
	}
	s.running = true
	s.runCtx = runCtx
	s.done = make(chan struct{})
	s.failures = map[string]error{}
	err := s.scheduleAllLocked()
	s.mu.Unlock()

	if err == nil {
		err = s.startObserving()
	}
	if err == nil {
		select {
		case <-ctx.Done():
		case <-s.closeCh:
		}
	}
	s.stopObserving()
	return errors.Join(append([]error{err}, s.stop(cancel)...)...)
}

func (s *scheduler) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.running
}

// scheduleAllLocked creates the trigger of each active job, returning
// the error of the first one that cannot be created. The mutex must be
// held.
func (s *scheduler) scheduleAllLocked() error {
	for _, e := range s.entries {
		if err := s.scheduleLocked(e, schedulerRunMessage); err != nil {
			return err
		}
	}
	return nil
}

// scheduleLocked creates the trigger of the job of the entry, when the
// scheduler runs and the job is active, failing with the error wrapping
// ErrSchedule, of the message, when it cannot be created. The mutex must
// be held.
func (s *scheduler) scheduleLocked(
	e *entry,
	message string,
) error {
	if s.runCtx == nil || !e.job.active {
		return nil
	}
	t, err := s.triggers.NewCron(TriggerIdPrefix+e.id, e.job.schedule, s.callback(s.runCtx, e))
	if err != nil {
		return newErrSchedule(message, e.id, err)
	}
	e.trigger = t
	return nil
}

// unscheduleLocked closes the trigger of the job of the entry, if any, a
// run under way ending as it would. The mutex must be held.
func (s *scheduler) unscheduleLocked(
	e *entry,
) {
	if e.trigger != nil {
		_ = e.trigger.Close() // always nil
		e.trigger = nil
	}
}

// stop closes the triggers, so that no run of a job starts, cancels the
// context of the runs under way, waits for them, and ends the run,
// returning the failures of the last runs of the jobs, in job id order.
func (s *scheduler) stop(
	cancel context.CancelFunc,
) []error {
	s.mu.Lock()
	for _, e := range s.entries {
		s.unscheduleLocked(e)
	}
	s.runCtx = nil
	s.mu.Unlock()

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

// callback returns the callback of the trigger of the job of the entry,
// running its current configuration with the context, unless the context
// is done, as the scheduler stops, or a run of a replaced trigger is under
// way, and keeping the failure of the run, or clearing the one of the
// previous run, unless the run was skipped, or ended by the stop.
func (s *scheduler) callback(
	ctx context.Context,
	e *entry,
) flam.TriggerCallback {
	return func() error {
		s.gate.RLock()
		defer s.gate.RUnlock()

		if ctx.Err() != nil {
			return nil
		}
		s.mu.Lock()
		j := e.job
		s.mu.Unlock()
		if !e.busy.TryLock() {
			s.signal(flam.LogDebug, schedulerSkippedMessage, j, container.Bag{})
			return nil
		}
		defer e.busy.Unlock()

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

	var result error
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

		result = j.job.Run(jobCtx)
		returned = true
		if !value.IsNil(result) {
			err = newErrJob(schedulerJobMessage, j.id, result)
		}
	}()
	<-done

	// a timer that cannot be stopped has fired, or is firing: the failure
	// of the job is joined to the timeout, unless the job returned the
	// cause of its context, the timeout itself, so as not to report it
	// twice
	if timer != nil && !timer.Stop() {
		if errors.Is(result, ErrTimeout) {
			err = nil
		}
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
