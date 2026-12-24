package broker

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	flambroker "github.com/cjdias/flam-in-go/pkg/flam/broker"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/backoff"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/poller"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs/queues/internal/base"
)

// worker is the [flam.IWatchdogProcess] running the jobs of a queue, with
// one subscription to the topic of the queue per job it runs at once.
type worker struct {
	id          string
	queue       *queue
	handlers    map[string]flam.IJobHandler
	concurrency int
	backoff     time.Duration
	maxBackoff  time.Duration
	deadTopic   string // "" to drop the dead jobs once logged
	poller      *poller.Poller
}

// compile time check that *worker implements IWatchdogProcess
var _ flam.IWatchdogProcess = (*worker)(nil)

func (w *worker) Id() string {
	return w.id
}

func (w *worker) IsRunning() bool {
	return w.poller.IsRunning()
}

// Run subscribes to the topic of the queue as many times as its
// concurrency, each subscription being a process of
// [flambroker.NewProcess], subscribing again after a failure, and runs the
// jobs it receives, until the context is done or the worker is closed.
// The subscriptions then close, waiting for the jobs under way, whose
// context is done once the stop timeout elapses. A nil context never
// ends. It returns the errors of the subscriptions joined, such as the
// one of a broker closed, fails with jobs.ErrRunning when the worker runs
// already, and returns at once once the worker is closed.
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

	handler := func(_ context.Context, msg flam.IBrokerMessage) error {
		return w.deliver(run, msg)
	}
	errs := make([]error, w.concurrency)
	var wg sync.WaitGroup
	for i := range w.concurrency {
		// fails only for a nil broker or handler, which neither is
		p, _ := flambroker.NewProcess(w.id+"-"+strconv.Itoa(i+1), w.queue.broker, w.queue.topic, handler,
			flambroker.WithClock(w.queue.clock), flambroker.WithLogger(w.queue.logger))
		wg.Go(func() { errs[i] = p.Run(run.Ctx) })
	}
	wg.Wait()
	return errors.Join(errs...)
}

// Close stops the worker, making a Run under way close its subscriptions
// and return once the jobs under way end, and the later ones return at
// once.
func (w *worker) Close() error {
	w.poller.Close()
	return nil
}

// deliver runs the job of the message with its handler, with the work
// context of the run, returning nil for the broker to acknowledge the
// message once the job is done, published again for its retry, or dead.
//
// A failed attempt is retried by publishing the job again, with its
// attempt counted, after the backoff of the attempt, during which the
// message stays unacknowledged. A job out of attempts is dead: logged,
// and published on the dead topic, when the queue has one. When the
// retry or the dead job cannot be published, or the worker stops while
// the job fails or waits for its retry, deliver returns the error of the
// attempt, leaving the message unacknowledged, for the broker to deliver
// it again when it supports it, the attempt being then not counted. A
// message received once the worker is stopping is left unacknowledged at
// once, its job not run. A message that is no job is logged and
// acknowledged, as delivering it again would fail again.
func (w *worker) deliver(
	run *poller.Run,
	msg flam.IBrokerMessage,
) error {
	if run.Ctx.Err() != nil {
		return errStopping
	}
	var env envelope
	if err := json.Unmarshal(msg.Payload(), &env); err != nil || env.Id == "" || env.Kind == "" || env.Attempt < 1 {
		if err == nil {
			err = errNoJob
		}
		w.queue.log(flam.LogError, newErrDecode(workerDecodeMessage, w.queue.id, msg.Id(), err))
		return nil
	}

	j := &job{queue: w.queue.id, env: env}
	err := base.Handle(run.Work, w.handlers, j)
	switch {
	case err == nil:
		return nil
	case run.Work.Err() != nil:
		return err
	case env.Attempt >= env.MaxAttempts:
		return w.bury(run, j, err)
	}

	w.queue.log(flam.LogWarning, err)
	if !w.wait(run.Ctx, backoff.Delay(w.backoff, w.maxBackoff, env.Attempt)) {
		return err
	}
	retry := env
	retry.Attempt++
	retry.LastError = err.Error()
	if perr := w.queue.broker.Publish(run.Base, w.queue.topic, retry.encode(), nil); perr != nil {
		w.queue.log(flam.LogError, newErrPublish(workerRetryMessage, j, perr))
		return err
	}
	return nil
}

// bury publishes the dead job on the dead topic, when the queue has one,
// then logs it with the context of the error, such as the panic of the
// handler, returning nil, or, when it cannot be published, logs the
// failure and returns the error of the attempt.
func (w *worker) bury(
	run *poller.Run,
	j *job,
	err *flam.Error,
) error {
	if w.deadTopic != "" {
		dead := j.env
		dead.LastError = err.Error()
		if perr := w.queue.broker.Publish(run.Base, w.deadTopic, dead.encode(), nil); perr != nil {
			w.queue.log(flam.LogError, newErrPublish(workerBuryMessage, j, perr))
			return err
		}
	}
	w.queue.log(flam.LogError, base.DeadError(j, err))
	return nil
}

// wait waits for the delay, timed by the clock of the queue, returning
// true, or until the run context is done, returning false.
func (w *worker) wait(
	runCtx context.Context,
	delay time.Duration,
) bool {
	timer := w.queue.clock.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C():
		return true
	case <-runCtx.Done():
		return false
	}
}

// Messages of the errors of the worker.
const (
	workerDecodeMessage = "unable to decode job message"
	workerRetryMessage  = "unable to retry job"
	workerBuryMessage   = "unable to bury job"
)
