package outbox

import (
	"context"
	"encoding/json"
	"time"

	"gorm.io/plugin/dbresolver"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/backoff"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/poller"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/token"
)

// relay is the [flam.IWatchdogProcess] publishing the messages of the
// outbox with a broker.
type relay struct {
	id         string // the process id
	relayId    string
	conn       flam.IDatabaseConnection
	broker     flam.IBroker
	clock      flam.IClock
	poll       time.Duration
	batch      int
	lease      time.Duration
	backoff    time.Duration
	maxBackoff time.Duration
	delete     bool
	retention  time.Duration
	cleanup    time.Duration
	poller     *poller.Poller
}

// compile time check that *relay implements IWatchdogProcess
var _ flam.IWatchdogProcess = (*relay)(nil)

func (r *relay) Id() string {
	return r.id
}

func (r *relay) IsRunning() bool {
	return r.poller.IsRunning()
}

// Run publishes the messages of the outbox, a batch after the other,
// polling again once a batch is not full or published none of its
// messages, until the context is done or the relay is closed, the batch
// under way being completed: once the stop timeout elapses, the publish
// under way is cancelled and the messages of the batch left unpublished
// are released, for a relay to claim them at once. A nil context never
// ends. It returns nil, the failures being logged, fails with ErrRunning
// when the relay runs already, and returns at once once the relay is
// closed.
func (r *relay) Run(
	ctx context.Context,
) error {
	run, status := r.poller.Begin(ctx)
	switch status {
	case poller.Closed:
		return nil
	case poller.Running:
		return newErrRunning(relayRunMessage, r.relayId)
	}
	defer run.End()

	for run.Ctx.Err() == nil {
		r.clean(run.Base)
		if !r.publishBatch(run.Base, run.Work) {
			r.wait(run.Ctx)
		}
	}
	return nil
}

// Close stops the relay, making a Run under way return once its batch is
// completed, and the later ones return at once.
func (r *relay) Close() error {
	r.poller.Close()
	return nil
}

// wait waits for the poll delay, or until the run context is done.
func (r *relay) wait(
	runCtx context.Context,
) {
	timer := r.clock.NewTimer(r.poll)
	defer timer.Stop()
	select {
	case <-timer.C():
	case <-runCtx.Done():
	}
}

// clean deletes the sent messages past their retention, once per cleanup
// delay, logging the failure.
func (r *relay) clean(
	ctx context.Context,
) {
	now, due := r.poller.Due(r.cleanup)
	if !due {
		return
	}
	err := r.conn.WithContext(ctx).
		Where("sent_at IS NOT NULL AND sent_at < ?", now.Add(-r.retention)).
		Delete(&Row{}).Error
	if err != nil {
		r.poller.Log(flam.LogError, newErrCleanup(relayCleanMessage, r.relayId, err))
	}
}

// publishBatch claims a batch of messages, then publishes them in order
// with the publish context, returning whether the batch was full and at
// least one of its messages was published, so that more messages may be
// pending: a batch none of whose messages could be claimed or published,
// such as when the database or the broker keeps failing, makes Run wait
// for the poll delay rather than select the same messages again at once.
// Once a message of a topic fails, or cannot be claimed, the later
// messages of the topic are left for later, keeping their order, as are
// the messages left once the publish context is done.
func (r *relay) publishBatch(
	ctx context.Context,
	publishCtx context.Context,
) bool {
	rows, claimed := r.claim(ctx)

	failed := map[string]bool{}
	published := 0
	for _, row := range claimed {
		if failed[row.Topic] || publishCtx.Err() != nil {
			r.record(ctx, &row, map[string]any{"locked_until": nil})
			continue
		}
		if err := r.publish(publishCtx, &row); err != nil {
			if publishCtx.Err() != nil {
				r.record(ctx, &row, map[string]any{"locked_until": nil})
				continue
			}
			failed[row.Topic] = true
			r.poller.Log(flam.LogWarning, err)
			r.record(ctx, &row, map[string]any{
				"attempts":        row.Attempts + 1,
				"next_attempt_at": r.poller.Now().Add(backoff.Delay(r.backoff, r.maxBackoff, row.Attempts+1)),
				"locked_until":    nil,
				"last_error":      err.Error(),
			})
			continue
		}
		published++
		if r.delete {
			r.record(ctx, &row, nil)
		} else {
			r.record(ctx, &row, map[string]any{"sent_at": r.poller.Now(), "locked_until": nil})
		}
	}
	return published > 0 && rows == r.batch
}

// claim selects a batch of messages, then claims them with a single
// update, under a claim token of the batch and a lease, failing for the
// messages another relay claimed, published or failed meanwhile, and
// reads back the messages claimed. It returns the number of messages
// selected, and the messages claimed to publish, in id order: a message
// of a topic whose earlier selected message was not claimed is released
// rather than published, keeping the order of the topic. The messages
// claimed by a batch whose read back fails stay claimed until their lease
// expires.
func (r *relay) claim(
	ctx context.Context,
) (int, []Row) {
	now := r.poller.Now()
	db := r.conn.Clauses(dbresolver.Write).WithContext(ctx)
	var rows []Row
	err := db.
		Where("sent_at IS NULL AND (next_attempt_at IS NULL OR next_attempt_at <= ?) AND (locked_until IS NULL OR locked_until <= ?)", now, now).
		Where("NOT EXISTS (SELECT 1 FROM "+Table+" e WHERE e.topic = "+Table+".topic AND e.id < "+Table+".id AND e.sent_at IS NULL AND (e.locked_until > ? OR e.next_attempt_at > ?))", now, now).
		Order("id").
		Limit(r.batch).
		Find(&rows).Error
	if err != nil {
		r.poller.Log(flam.LogError, newErrClaim(relayClaimMessage, r.relayId, err))
		return 0, nil
	}
	if len(rows) == 0 {
		return 0, nil
	}

	ids := make([]uint64, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	claimToken := token.New()
	err = db.Model(&Row{}).
		Where("id IN ? AND sent_at IS NULL AND (next_attempt_at IS NULL OR next_attempt_at <= ?) AND (locked_until IS NULL OR locked_until <= ?)", ids, now, now).
		Updates(map[string]any{"token": claimToken, "locked_until": now.Add(r.lease)}).Error
	var won []Row
	if err == nil {
		err = db.Where("id IN ? AND token = ?", ids, claimToken).Find(&won).Error
	}
	if err != nil {
		r.poller.Log(flam.LogError, newErrClaim(relayClaimMessage, r.relayId, err))
		return len(rows), nil
	}

	byID := make(map[uint64]Row, len(won))
	for _, row := range won {
		byID[row.ID] = row
	}
	skipped := map[string]bool{}
	claimed := make([]Row, 0, len(won))
	for _, row := range rows {
		c, ok := byID[row.ID]
		switch {
		case !ok:
			skipped[row.Topic] = true
		case skipped[row.Topic]:
			r.record(ctx, &c, map[string]any{"locked_until": nil})
		default:
			claimed = append(claimed, c)
		}
	}
	return len(rows), claimed
}

// publish publishes the message with the broker, returning the error
// failing it, if any.
func (r *relay) publish(
	ctx context.Context,
	row *Row,
) *flam.Error {
	var headers map[string]string
	if row.Headers != "" {
		if err := json.Unmarshal([]byte(row.Headers), &headers); err != nil {
			return newErrDecode(relayPublishMessage, r.relayId, row, err)
		}
	}
	if err := r.broker.Publish(ctx, row.Topic, row.Payload, headers); err != nil {
		return newErrPublish(relayPublishMessage, r.relayId, row, r.broker.Id(), err)
	}
	return nil
}

// record updates the message with the values, or deletes it when nil, as
// long as the relay holds its claim, logging the failure.
func (r *relay) record(
	ctx context.Context,
	row *Row,
	values map[string]any,
) {
	lost, err := poller.Record(r.conn.WithContext(ctx), &Row{}, row.ID, row.Token, values)
	switch {
	case err != nil:
		r.poller.Log(flam.LogError, newErrRecord(relayRecordMessage, r.relayId, row, err))
	case lost:
		r.poller.Log(flam.LogWarning, newErrLeaseLost(relayRecordMessage, r.relayId, row))
	}
}

// Messages of the errors of the relay.
const (
	relayRunMessage     = "unable to run outbox relay"
	relayClaimMessage   = "unable to claim outbox messages"
	relayPublishMessage = "unable to publish outbox message"
	relayRecordMessage  = "unable to record outbox message outcome"
	relayCleanMessage   = "unable to clean up outbox messages"
)
