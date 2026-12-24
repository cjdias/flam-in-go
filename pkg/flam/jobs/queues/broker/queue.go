package broker

import (
	"context"
	"sync"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/poller"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/token"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs/queues/internal/base"
)

// queue is the [flam.IJobQueue] of the [Driver] driver, publishing its
// jobs on the topic of its broker.
type queue struct {
	id          string
	broker      flam.IBroker
	topic       string
	clock       flam.IClock
	maxAttempts int
	logger      flam.ILogger // nil without logger
	worker      *worker

	mu     sync.Mutex
	closed bool
}

// compile time check that *queue implements IJobQueue
var _ flam.IJobQueue = (*queue)(nil)

func (q *queue) Id() string {
	return q.id
}

// Close closes the queue and stops its worker, but not its broker, which
// its factory owns. It returns nil, and calling it again is a no-op.
func (q *queue) Close() error {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	return q.worker.Close()
}

// Enqueue publishes the job on the topic of the queue, failing with the
// error wrapping jobs.ErrUnsupportedOption for the options a broker
// cannot honour, and with the one wrapping jobs.ErrEnqueue when the broker
// refuses it.
func (q *queue) Enqueue(
	ctx context.Context,
	kind string,
	payload any,
	opts ...flam.JobOption,
) (string, error) {
	q.mu.Lock()
	closed := q.closed
	q.mu.Unlock()
	options, encoded, perr := base.Prepare(q.id, closed, kind, payload, opts)
	if perr != nil {
		return "", perr
	}
	if options.Tx != nil || options.Key != "" || !options.RunAt.IsZero() || options.Delay > 0 {
		return "", base.NewErrUnsupportedOption(base.EnqueueMessage, q.id, kind)
	}

	env := envelope{
		Id:          token.New(),
		Kind:        kind,
		Payload:     encoded,
		Attempt:     1,
		MaxAttempts: q.maxAttempts,
		EnqueuedAt:  poller.Now(q.clock),
	}
	if options.MaxAttempts > 0 {
		env.MaxAttempts = options.MaxAttempts
	}
	if err := q.broker.Publish(ctx, q.topic, env.encode(), nil); err != nil {
		return "", base.NewErrEnqueue(base.EnqueueMessage, q.id, kind, err)
	}
	return env.Id, nil
}

// Notify does nothing, as the broker delivers each job once published,
// with no idle worker to wake.
func (q *queue) Notify(
	ctx context.Context,
) {
	_ = ctx // a statement, as the coverage check takes an empty body as uncovered
}

func (q *queue) Worker() flam.IWatchdogProcess {
	return q.worker
}

// log logs the error at the level on jobs.LogChannel, with its context, when
// the queue has a logger.
func (q *queue) log(
	level flam.LogLevel,
	err *flam.Error,
) {
	poller.Log(q.logger, jobs.LogChannel, level, err)
}
