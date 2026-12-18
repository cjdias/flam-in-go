package scheduler

import (
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
)

// Jobs returns the ids of the jobs, sorted.
func (s *scheduler) Jobs() []string {
	ids := make([]string, 0, len(s.entries))
	for _, e := range s.entries {
		ids = append(ids, e.id)
	}
	return ids
}

// Schedule returns the schedule of the job, and whether it is active,
// failing with ErrUnknownJob for an id of no job.
func (s *scheduler) Schedule(
	id string,
) (flam.CronSchedule, bool, error) {
	e, err := s.entry(id, controlScheduleMessage)
	if err != nil {
		return flam.CronSchedule{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	return e.job.schedule, e.job.active, nil
}

// Next returns the time the job runs next, as told by its trigger, or the
// zero time without trigger, failing with ErrUnknownJob for an id of no
// job.
func (s *scheduler) Next(
	id string,
) (time.Time, error) {
	e, err := s.entry(id, controlScheduleMessage)
	if err != nil {
		return time.Time{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if e.trigger == nil {
		return time.Time{}, nil
	}
	return e.trigger.Next(), nil
}

// Reschedule replaces the schedule of the job, failing with
// ErrUnknownJob for an id of no job, ErrSchedule when the schedule is
// invalid, checked before anything changes, or when the trigger of the new
// schedule cannot be created, and ErrClosed once the scheduler is closed.
func (s *scheduler) Reschedule(
	id string,
	schedule flam.CronSchedule,
) error {
	e, err := s.entry(id, controlReconfigureMessage)
	if err != nil {
		return err
	}
	if err := s.triggers.ValidateCron(TriggerIdPrefix+id, schedule); err != nil {
		return newErrSchedule(controlReconfigureMessage, id, err)
	}
	return s.reconfigure(e, func(j *job) { j.schedule = schedule })
}

// SetActive resumes or pauses the job, failing as Reschedule does.
func (s *scheduler) SetActive(
	id string,
	active bool,
) error {
	e, err := s.entry(id, controlReconfigureMessage)
	if err != nil {
		return err
	}
	return s.reconfigure(e, func(j *job) { j.active = active })
}

// entry returns the entry of the job of the id, failing with the error
// wrapping ErrUnknownJob, of the message, for an id of no job.
func (s *scheduler) entry(
	id string,
	message string,
) (*entry, error) {
	e, ok := s.byId[id]
	if !ok {
		return nil, newErrUnknownJob(message, id)
	}
	return e, nil
}

// reconfigure replaces the job of the entry with a copy changed by the
// function, failing with ErrClosed once the scheduler is closed.
func (s *scheduler) reconfigure(
	e *entry,
	change func(j *job),
) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return newErrClosed(controlReconfigureMessage, e.id)
	}
	next := *e.job
	change(&next)
	changed, err := s.replaceLocked(e, &next)
	s.mu.Unlock()

	s.signalReconfigured(next.id, changed, err)
	return err
}

// replaceLocked replaces the job of the entry, unless equal, replacing
// its trigger too while the scheduler runs, a run of the replaced trigger
// under way ending as it would. It reports whether the job changed, along
// with the error wrapping ErrSchedule when the new trigger cannot be
// created, the job being left without trigger then. The mutex must be
// held.
func (s *scheduler) replaceLocked(
	e *entry,
	next *job,
) (bool, error) {
	if e.job.equal(next) {
		return false, nil
	}
	s.unscheduleLocked(e)
	e.job = next
	return true, s.scheduleLocked(e, controlReconfigureMessage)
}

// signalReconfigured signals the reconfiguration of the job of the id to
// the logger, if any: its failure, or else its change.
func (s *scheduler) signalReconfigured(
	id string,
	changed bool,
	err error,
) {
	j := &job{id: id}
	switch {
	case err != nil:
		s.signal(flam.LogError, controlFailedMessage, j, container.Bag{ContextFieldError: err})
	case changed:
		s.signal(flam.LogInfo, controlReconfiguredMessage, j, container.Bag{})
	}
}

// equal reports whether the jobs are configured alike, so that replacing
// one with the other changes nothing.
func (j *job) equal(
	other *job,
) bool {
	return j.id == other.id &&
		j.schedule.Spec == other.schedule.Spec &&
		j.schedule.Seconds == other.schedule.Seconds &&
		j.schedule.Location == other.schedule.Location &&
		j.active == other.active &&
		j.timeout == other.timeout &&
		j.lockerId == other.lockerId &&
		j.lockKey == other.lockKey &&
		j.lockTTL == other.lockTTL
}

// Messages of the errors of the control methods, and signalled to the
// logger.
const (
	controlScheduleMessage     = "unable to read scheduled job"
	controlReconfigureMessage  = "unable to reconfigure scheduled job"
	controlReconfiguredMessage = "scheduled job reconfigured"
	controlFailedMessage       = "scheduled job reconfiguration failed"
)
