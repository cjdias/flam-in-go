package jobs

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"time"

	"gorm.io/gorm/clause"
	"gorm.io/plugin/dbresolver"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/poller"
)

// queue is the [flam.IJobQueue] created by the creator of the bundle.
type queue struct {
	id          string
	conn        flam.IDatabaseConnection
	clock       flam.IClock
	broker      flam.IBroker // nil without wakeup notifications
	topic       string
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

// Close closes the queue and stops its worker. It returns nil, and
// calling it again is a no-op.
func (q *queue) Close() error {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	return q.worker.Close()
}

func (q *queue) Enqueue(
	ctx context.Context,
	kind string,
	payload any,
	opts ...flam.JobOption,
) (string, error) {
	options := flam.JobOptions{}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	q.mu.Lock()
	closed := q.closed
	q.mu.Unlock()
	switch {
	case closed:
		return "", newErrClosed(queueEnqueueMessage, q.id, kind)
	case kind == "":
		return "", newErrInvalidKind(queueEnqueueMessage, q.id, kind)
	case options.MaxAttempts < 0:
		return "", newErrInvalidOption(queueEnqueueMessage, q.id, kind)
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", newErrEncode(queueEnqueueMessage, q.id, kind, err)
	}

	id, err := q.insert(ctx, kind, encoded, options)
	if err != nil {
		return "", newErrEnqueue(queueEnqueueMessage, q.id, kind, err)
	}
	if options.Tx == nil {
		q.Notify(ctx)
	}
	return id, nil
}

func (q *queue) Notify(
	ctx context.Context,
) {
	q.worker.wake()
	if q.broker == nil {
		return
	}
	if err := q.broker.Publish(ctx, q.topic, []byte(q.id), nil); err != nil {
		q.log(flam.LogWarning, newErrWakeup(queueNotifyMessage, q.id, q.broker.Id(), err))
	}
}

func (q *queue) Worker() flam.IWatchdogProcess {
	return q.worker
}

// now returns the time of the clock, in UTC, truncated to the microsecond
// as the databases store it.
func (q *queue) now() time.Time {
	return poller.Now(q.clock)
}

// insert stores the job, or finds the one of its deduplication key, and
// returns its id.
func (q *queue) insert(
	ctx context.Context,
	kind string,
	payload []byte,
	options flam.JobOptions,
) (string, error) {
	now := q.now()
	row := Row{
		Queue:       q.id,
		Kind:        kind,
		Payload:     payload,
		State:       StatePending,
		MaxAttempts: q.maxAttempts,
		RunAt:       now.Add(options.Delay),
		EnqueuedAt:  now,
	}
	if !options.RunAt.IsZero() {
		row.RunAt = options.RunAt.UTC().Truncate(time.Microsecond)
	}
	if options.MaxAttempts > 0 {
		row.MaxAttempts = options.MaxAttempts
	}
	if options.Key != "" {
		row.DedupKey = &options.Key
	}

	db := options.Tx
	if db == nil {
		db = q.conn.Gorm()
	}
	db = db.WithContext(ctx)
	if row.DedupKey == nil {
		if err := db.Create(&row).Error; err != nil {
			return "", err
		}
		return strconv.FormatUint(row.ID, 10), nil
	}

	// The insert of a stored key is ignored, but its outcome cannot tell
	// which job holds the key on every database: MySQL, with the
	// "clientFoundRows" parameter, counts the row of the key as affected
	// by the ON DUPLICATE KEY UPDATE gorm writes, and its last insert id
	// is no id of the queue. The id is thus read back by the key, from the
	// write sources, which the transaction of the caller sees too.
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return "", err
	}
	var stored Row
	err := db.Clauses(dbresolver.Write).Select("id").Where("queue = ? AND dedup_key = ?", q.id, options.Key).Take(&stored).Error
	if err != nil {
		return "", err
	}
	return strconv.FormatUint(stored.ID, 10), nil
}

// log logs the error at the level on LogChannel, with its context, when
// the queue has a logger.
func (q *queue) log(
	level flam.LogLevel,
	err *flam.Error,
) {
	poller.Log(q.logger, LogChannel, level, err)
}

// Messages of the errors of the queue.
const (
	queueEnqueueMessage = "unable to enqueue job"
	queueNotifyMessage  = "unable to notify job queue"
)
