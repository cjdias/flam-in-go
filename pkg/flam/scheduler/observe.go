package scheduler

import (
	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
)

// observedPaths are the configuration paths the scheduler observes when
// set to, by observer id: the configurations of the jobs, and their
// defaults.
var observedPaths = []struct {
	id   string
	path string
}{
	{JobObserverId, JobConfigPath},
	{JobDefaultsObserverId, JobDefaultsConfigPath},
}

// startObserving observes the configuration of the jobs, when the
// scheduler is set to, so that its changes reconfigure them, failing with
// the error wrapping ErrObserve when an observer cannot be added, none
// being left then.
func (s *scheduler) startObserving() error {
	if !s.observe {
		return nil
	}
	for _, o := range observedPaths {
		if err := s.config.AddObserver(o.id, o.path, s.observer); err != nil {
			s.stopObserving()
			return newErrObserve(schedulerRunMessage, err)
		}
	}
	return nil
}

// stopObserving stops observing the configuration of the jobs, a call
// under way ending as it would.
func (s *scheduler) stopObserving() {
	if !s.observe {
		return
	}
	for _, o := range observedPaths {
		if s.config.HasObserver(o.id, o.path) {
			_ = s.config.RemoveObserver(o.id) // the observer exists
		}
	}
}

// observer is the configuration observer of the scheduler, reading the
// configuration of every job again on each change.
func (s *scheduler) observer(
	_ any,
	_ any,
) {
	for _, e := range s.entries {
		s.reload(e)
	}
}

// reload reads the configuration of the job of the entry again, and,
// when it differs from the one last read, replaces the job with it, so
// that a job changed by the control methods is replaced only once its
// configuration changes. A configuration that cannot be read, such as an
// invalid schedule, leaves the job as it is, its failure signalled to the
// logger, if any.
func (s *scheduler) reload(
	e *entry,
) {
	s.mu.Lock()
	scheduled, configured := e.job.job, e.configured
	s.mu.Unlock()

	next, err := newJob(s.config, s.lockers, s.triggers, e.id, scheduled)
	if err != nil {
		s.signal(flam.LogError, controlFailedMessage, &job{id: e.id}, container.Bag{ContextFieldError: err})
		return
	}
	if next.equal(configured) {
		return
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	e.configured = next
	changed, err := s.replaceLocked(e, next)
	s.mu.Unlock()

	s.signalReconfigured(e.id, changed, err)
}
