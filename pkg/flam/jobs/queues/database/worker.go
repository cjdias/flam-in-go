package database

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/plugin/dbresolver"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/backoff"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/poller"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/token"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs/queues/internal/base"
)

// worker is the [flam.IWatchdogProcess] running the jobs of a queue.
type worker struct {
	id          string
	queue       *queue
	handlers    map[string]flam.IJobHandler
	poll        time.Duration
	concurrency int
	lease       time.Duration
	backoff     time.Duration
	maxBackoff  time.Duration
	retention   time.Duration
	cleanup     time.Duration
	skipLocked  bool
	poller      *poller.Poller

	wakeCh chan struct{} // holds a pending wakeup
}

// compile time check that *worker implements IWatchdogProcess
var _ flam.IWatchdogProcess = (*worker)(nil)

func (w *worker) Id() string {
	return w.id
}

func (w *worker) IsRunning() bool {
	return w.poller.IsRunning()
}

// Run claims and runs the jobs of the queue, up to the concurrency at
// once, until the context is done or the worker is closed, then waits for
// the jobs under way, whose context is done once the stop timeout
// elapses. A nil context never ends. It returns nil, the failures being
// logged, fails with jobs.ErrRunning when the worker runs already, and returns
// at once once the worker is closed.
func (w *worker) Run(
	ctx context.Context,
) error {
	run, status := w.poller.Begin(ctx)
	switch status {
	case poller.Closed:
		return nil
	case poller.Running:
		return base.NewErrRunning(base.RunMessage, w.queue.id)
	}
	defer run.End()

	if sub := w.subscribe(run.Ctx); sub != nil {
		defer func() { _ = sub.Close() }()
	}

	var wg sync.WaitGroup
	w.dispatch(run, &wg)
	wg.Wait()
	return nil
}

// Close stops the worker, making a Run under way stop claiming jobs and
// return once the jobs under way end, and the later ones return at once.
func (w *worker) Close() error {
	w.poller.Close()
	return nil
}

// wake makes an idle worker poll at once.
func (w *worker) wake() {
	select {
	case w.wakeCh <- struct{}{}:
	default:
	}
}

// subscribe subscribes to the wakeup notifications of the queue, when it
// has a broker, returning the subscription, or nil without one or when
// the subscription fails, which is logged.
func (w *worker) subscribe(
	ctx context.Context,
) flam.IBrokerSubscription {
	b := w.queue.broker
	if b == nil {
		return nil
	}
	sub, err := b.Subscribe(ctx, w.queue.topic, func(context.Context, flam.IBrokerMessage) error {
		w.wake()
		return nil
	})
	if err != nil {
		w.queue.log(flam.LogWarning, newErrWakeup(base.RunMessage, w.queue.id, b.Id(), err))
		return nil
	}
	return sub
}

// dispatch claims, in one batch, as many jobs as slots are free, running
// each in a goroutine of the wait group with the work context of the run,
// and waits for the poll delay or a wakeup when none is pending, until the
// context of the run is done.
func (w *worker) dispatch(
	run *poller.Run,
	wg *sync.WaitGroup,
) {
	slots := make(chan struct{}, w.concurrency)
	for run.Ctx.Err() == nil {
		w.clean(run.Base)
		select {
		case slots <- struct{}{}:
		case <-run.Ctx.Done():
			return
		}
		free := 1 + acquire(slots, w.concurrency-1)

		claimed, err := w.claim(run.Base, free)
		if err != nil {
			w.queue.log(flam.LogError, err)
		}
		for range free - len(claimed) {
			<-slots
		}
		if len(claimed) == 0 {
			if !w.wait(run.Ctx) {
				return
			}
			continue
		}
		for _, j := range claimed {
			wg.Go(func() {
				defer func() { <-slots }()
				w.execute(run.Base, run.Work, j)
			})
		}
	}
}

// wait waits for the poll delay or a wakeup, returning false once the run
// context is done.
func (w *worker) wait(
	runCtx context.Context,
) bool {
	timer := w.queue.clock.NewTimer(w.poll)
	defer timer.Stop()
	select {
	case <-timer.C():
	case <-w.wakeCh:
	case <-runCtx.Done():
		return false
	}
	return true
}

// clean deletes the completed jobs of the queue past their retention,
// once per cleanup delay, logging the failure.
func (w *worker) clean(
	ctx context.Context,
) {
	now, due := w.poller.Due(w.cleanup)
	if !due {
		return
	}
	err := w.queue.conn.WithContext(ctx).
		Where("queue = ? AND state = ? AND finished_at < ?", w.queue.id, StateDone, now.Add(-w.retention)).
		Delete(&Row{}).Error
	if err != nil {
		w.queue.log(flam.LogError, newErrCleanup(workerCleanMessage, w.queue.id, err))
	}
}

// claim claims, in one batch, up to limit jobs of the queue to run, in run
// time order, the pending ones whose run time is reached and the running
// ones whose lease expired, making dead the ones out of attempts, and
// returns them, or none when none is claimable.
//
// It selects the ids of the claimable jobs, then claims them with one
// update giving them the same new claim token, conditioned on their being
// still claimable, so that the jobs another worker claimed in between are
// left out, and reads back the jobs holding the token. As the claim of a
// job is fenced by its id along with its token, the jobs of a batch may
// share their token. When jobs were selected but none of them could be run,
// as when another worker claimed them all first, it claims again.
func (w *worker) claim(
	ctx context.Context,
	limit int,
) ([]*job, *flam.Error) {
	for {
		now := w.queue.now()
		var rows []Row
		selected := false
		attempt := func(tx *gorm.DB) error {
			var ids []uint64
			sel := w.claimable(tx.Model(&Row{}), now).Order("run_at, id").Limit(limit)
			if w.skipLocked {
				sel = sel.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate, Options: clause.LockingOptionsSkipLocked})
			}
			if err := sel.Pluck("id", &ids).Error; err != nil || len(ids) == 0 {
				return err
			}
			selected = true

			claimToken := token.New()
			res := w.claimable(tx.Model(&Row{}).Where("id IN ?", ids), now).
				Updates(map[string]any{
					"state":        StateRunning,
					"token":        claimToken,
					"locked_until": now.Add(w.lease),
					"attempt":      gorm.Expr("attempt + 1"),
				})
			if res.Error != nil || res.RowsAffected == 0 {
				return res.Error
			}
			return tx.Where("id IN ? AND token = ?", ids, claimToken).Order("run_at, id").Find(&rows).Error
		}

		db := w.queue.conn.Clauses(dbresolver.Write).WithContext(ctx)
		var err error
		if w.skipLocked {
			err = db.Transaction(attempt)
		} else {
			err = attempt(db)
		}
		if err != nil {
			return nil, newErrClaim(workerClaimMessage, w.queue.id, err)
		}

		claimed := make([]*job, 0, len(rows))
		for _, row := range rows {
			j := &job{row: row}
			if row.Attempt > row.MaxAttempts {
				w.bury(ctx, j, newErrLeaseExpired(base.ExecuteMessage, j), now)
				continue
			}
			claimed = append(claimed, j)
		}
		if len(claimed) > 0 || !selected {
			return claimed, nil
		}
	}
}

// claimable returns the statement restricted to the jobs of the queue
// claimable at the time: the pending ones whose run time is reached and
// the running ones whose lease expired.
func (w *worker) claimable(
	db *gorm.DB,
	now time.Time,
) *gorm.DB {
	return db.Where("queue = ? AND ((state = ? AND run_at <= ?) OR (state = ? AND locked_until <= ?))",
		w.queue.id, StatePending, now, StateRunning, now)
}

// execute runs the job with its handler, renewing its lease while it
// runs, and records its outcome: done, pending again after a backoff, or
// dead once out of attempts. A job failing once the stop timeout made its
// context done is released, pending again at once, its attempt not
// counted. A job whose claim was lost while it ran, its handler context
// being then done, records nothing, the worker holding it now recording
// its outcome.
func (w *worker) execute(
	ctx context.Context,
	handlerCtx context.Context,
	j *job,
) {
	jobCtx, cancel := context.WithCancel(handlerCtx)
	defer cancel()
	beat := w.heartbeat(ctx, j, cancel)
	err := base.Handle(jobCtx, w.handlers, j)
	if beat.stop() {
		return
	}
	now := w.queue.now()
	switch {
	case err == nil:
		w.complete(ctx, j, now)
	case handlerCtx.Err() != nil:
		w.record(ctx, j, map[string]any{
			"state":        StatePending,
			"locked_until": nil,
			"attempt":      j.row.Attempt - 1,
		})
	case j.row.Attempt >= j.row.MaxAttempts:
		w.bury(ctx, j, err, now)
	default:
		w.queue.log(flam.LogWarning, err)
		w.record(ctx, j, map[string]any{
			"state":        StatePending,
			"run_at":       now.Add(backoff.Delay(w.backoff, w.maxBackoff, j.row.Attempt)),
			"locked_until": nil,
			"last_error":   err.Error(),
		})
	}
}

// heartbeat is the renewal of the lease of a job while its handler runs,
// started by [worker.heartbeat].
type heartbeat struct {
	done  chan struct{} // closed to stop the renewal
	ended chan struct{} // closed once the renewal stopped
	lost  atomic.Bool   // set once the claim is found lost
}

// stop stops the renewal, waiting for a renewal under way, and tells
// whether the claim of the job was found lost.
func (h *heartbeat) stop() bool {
	close(h.done)
	<-h.ended
	return h.lost.Load()
}

// heartbeat starts the renewal of the lease of the job, every third of the
// lease of the worker, timed by the clock of the queue: a conditional
// update of its lock time to a lease from now, as long as the worker holds
// its claim, so that a job running longer than its lease is not taken as
// crashed, claimed again by another worker. When the update finds the
// claim lost, it logs it, calls cancel, making the handler context done,
// and stops. The failure of an update is logged, the next renewal trying
// again.
func (w *worker) heartbeat(
	ctx context.Context,
	j *job,
	cancel context.CancelFunc,
) *heartbeat {
	h := &heartbeat{done: make(chan struct{}), ended: make(chan struct{})}
	// at least the millisecond, so that each renewal changes the lock
	// time, which MySQL stores to the millisecond and, counting the rows
	// changed, would otherwise report as a claim lost
	interval := max(w.lease/3, time.Millisecond)
	timer := w.queue.clock.NewTimer(interval)
	go func() {
		defer close(h.ended)
		defer timer.Stop()
		for {
			select {
			case <-h.done:
				return
			case <-timer.C():
			}
			lost, err := poller.Record(w.queue.conn.WithContext(ctx), &Row{}, j.row.ID, j.row.Token,
				map[string]any{"locked_until": w.queue.now().Add(w.lease)})
			switch {
			case err != nil:
				w.queue.log(flam.LogWarning, newErrHeartbeat(workerHeartbeatMessage, j, err))
			case lost:
				h.lost.Store(true)
				w.queue.log(flam.LogWarning, newErrLeaseLost(workerHeartbeatMessage, j))
				cancel()
				return
			}
			timer.Reset(interval)
		}
	}()
	return h
}

// complete records the job as done, or deletes it without retention.
func (w *worker) complete(
	ctx context.Context,
	j *job,
	now time.Time,
) {
	if w.retention == 0 {
		w.record(ctx, j, nil)
		return
	}
	w.record(ctx, j, map[string]any{
		"state":        StateDone,
		"finished_at":  now,
		"locked_until": nil,
	})
}

// bury records the job as dead with the error, logging it with the
// context of the error, such as the panic of the handler.
func (w *worker) bury(
	ctx context.Context,
	j *job,
	err *flam.Error,
	now time.Time,
) {
	w.queue.log(flam.LogError, base.DeadError(j, err))
	w.record(ctx, j, map[string]any{
		"state":        StateDead,
		"finished_at":  now,
		"locked_until": nil,
		"last_error":   err.Error(),
	})
}

// record updates the job with the values, or deletes it when nil, as long
// as the worker holds its claim, logging the failure.
func (w *worker) record(
	ctx context.Context,
	j *job,
	values map[string]any,
) {
	lost, err := poller.Record(w.queue.conn.WithContext(ctx), &Row{}, j.row.ID, j.row.Token, values)
	switch {
	case err != nil:
		w.queue.log(flam.LogError, newErrRecord(workerRecordMessage, j, err))
	case lost:
		w.queue.log(flam.LogWarning, newErrLeaseLost(workerRecordMessage, j))
	}
}

// acquire takes up to n more slots of the channel without waiting,
// returning the number taken.
func acquire(
	slots chan struct{},
	n int,
) int {
	for taken := range n {
		select {
		case slots <- struct{}{}:
		default:
			return taken
		}
	}
	return n
}

// Messages of the errors of the worker.
const (
	workerClaimMessage     = "unable to claim job"
	workerRecordMessage    = "unable to record job outcome"
	workerHeartbeatMessage = "unable to renew job lease"
	workerCleanMessage     = "unable to clean up jobs"
)
