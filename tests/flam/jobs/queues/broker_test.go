package queues

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cjdias/flam-in-go/pkg/flam"
	flambroker "github.com/cjdias/flam-in-go/pkg/flam/broker"
	brokerredis "github.com/cjdias/flam-in-go/pkg/flam/broker/brokers/redis"
	"github.com/cjdias/flam-in-go/pkg/flam/config"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs/queues"
	"github.com/cjdias/flam-in-go/pkg/flam/jobs/queues/broker"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

func Test_BrokerCreator(t *testing.T) {
	t.Run("should refuse the invalid fields", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			field string
			value any
		}{
			{"empty broker", broker.ConfigFieldBroker, ""},
			{"empty topic", broker.ConfigFieldTopic, ""},
			{"non-string dead topic", broker.ConfigFieldDeadTopic, 1},
			{"empty process", broker.ConfigFieldProcess, ""},
			{"zero concurrency", broker.ConfigFieldConcurrency, 0},
			{"unparsable backoff", broker.ConfigFieldBackoff, "x"},
			{"max backoff under the backoff", broker.ConfigFieldMaxBackoff, "1ms"},
			{"zero max attempts", broker.ConfigFieldMaxAttempts, 0},
			{"non-duration stop timeout", broker.ConfigFieldStopTimeout, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				e := newBrokerEnv(t, brokerOptions{queue: container.Bag{tc.field: tc.value}})
				_, err := e.queues(t).Get("main")
				assertCause(t, errors.Unwrap(err), broker.ErrInvalidField, map[string]any{"id": "main", "field": tc.field})
			})
		}
	})

	t.Run("should take the missing fields from their defaults", func(t *testing.T) {
		e := newBrokerEnv(t, brokerOptions{values: map[string]any{broker.DefaultMaxAttemptsConfigPath: 7}})
		q := e.queue(t)
		testutil.Equal(t, "Id()", q.Id(), "main")
		testutil.Equal(t, "worker Id()", q.Worker().Id(), "jobs-main")
		enqueue(t, q, "kind", nil)
		testutil.Equal(t, "MaxAttempts", e.mem(t).envelopes(t, "flam.jobs.main")[0].MaxAttempts, 7)
	})

	t.Run("should refuse a broker that broadcasts, or cannot tell whether it does", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			mem  container.Bag
		}{
			{"broadcasting", container.Bag{memFieldBroadcasts: true}},
			{"silent", container.Bag{memFieldSilent: true}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				e := newBrokerEnv(t, brokerOptions{mem: tc.mem})
				_, err := e.queues(t).Get("main")
				testutil.Error(t, errors.Unwrap(err), broker.ErrBroadcast, "unable to create job queue: job queue broker broadcasts",
					map[string]any{"id": "main", "broker": "mem"})
			})
		}
	})

	t.Run("should refuse a nil handler", func(t *testing.T) {
		e := newBrokerEnv(t, brokerOptions{handlers: []flam.IJobHandler{nil}})
		_, err := e.queues(t).Get("main")
		testutil.Error(t, errors.Unwrap(err), jobs.ErrNilHandler, "unable to create job queue: nil job handler",
			map[string]any{"id": "main"})
	})

	t.Run("should fail with an unknown broker", func(t *testing.T) {
		e := newBrokerEnv(t, brokerOptions{queue: container.Bag{broker.ConfigFieldBroker: "missing"}})
		_, err := e.queues(t).Get("main")
		if !errors.Is(err, factory.ErrUnknownID) {
			t.Fatalf("Get() = %v, want ErrUnknownID", err)
		}
		assertCause(t, errors.Unwrap(err), broker.ErrBroker, map[string]any{"id": "main", "broker": "missing"})
	})

	t.Run("should fail without the broker bundle", func(t *testing.T) {
		e := newEnv(t, options{
			queue:   container.Bag{factory.ConfigFieldDriver: broker.Driver, broker.ConfigFieldBroker: "mem"},
			bundles: []flam.IBundle{config.NewBundle(), jobs.NewBundle(), queues.NewBundle()},
		})
		_, err := e.queues(t).Get("main")
		testutil.Error(t, errors.Unwrap(err), broker.ErrBroker, "unable to create job queue: unable to get job queue broker: "+
			"no broker factory, register the broker bundle", map[string]any{"id": "main", "broker": "mem"})
	})
}

func Test_BrokerQueue_Enqueue(t *testing.T) {
	ctx := context.Background()

	t.Run("should publish the job on the topic of the queue", func(t *testing.T) {
		e := newBrokerEnv(t, brokerOptions{queue: container.Bag{broker.ConfigFieldTopic: "mails"}})
		q := e.queue(t)
		id := enqueue(t, q, "mail", map[string]int{"user": 7}, nil)
		other := enqueue(t, q, "mail", nil, jobs.WithMaxAttempts(2))
		if id == "" || id == other {
			t.Fatalf("ids = %q and %q, want two distinct ones", id, other)
		}
		testutil.Equal(t, "envelopes", e.mem(t).envelopes(t, "mails"), []envelope{
			{Id: id, Kind: "mail", Payload: []byte(`{"user":7}`), Attempt: 1, MaxAttempts: 5, EnqueuedAt: ts},
			{Id: other, Kind: "mail", Payload: []byte("null"), Attempt: 1, MaxAttempts: 2, EnqueuedAt: ts},
		})
	})

	t.Run("should refuse the options a broker cannot honour", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			option flam.JobOption
		}{
			{"transaction", jobs.WithTx(&gorm.DB{})},
			{"deduplication key", jobs.WithKey("k")},
			{"run time", jobs.WithRunAt(ts.Add(time.Hour))},
			{"delay", jobs.WithDelay(time.Second)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				e := newBrokerEnv(t, brokerOptions{})
				_, err := e.queue(t).Enqueue(ctx, "mail", nil, tc.option)
				testutil.Error(t, err, jobs.ErrUnsupportedOption, "unable to enqueue job: unsupported job option",
					map[string]any{"id": "main", "kind": "mail"})
				testutil.Equal(t, "envelopes", e.mem(t).envelopes(t, "flam.jobs.main"), []envelope{})
			})
		}
	})

	t.Run("should refuse the invalid arguments", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			kind     string
			payload  any
			option   flam.JobOption
			sentinel error
			text     string
		}{
			{"empty kind", "", nil, nil, jobs.ErrInvalidKind, "unable to enqueue job: invalid job kind"},
			{"negative max attempts", "mail", nil, jobs.WithMaxAttempts(-1), jobs.ErrInvalidOption, "unable to enqueue job: invalid job option"},
			{"payload not encodable", "mail", make(chan int), nil, jobs.ErrEncode,
				"unable to enqueue job: unable to encode job payload: json: unsupported type: chan int"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				e := newBrokerEnv(t, brokerOptions{})
				_, err := e.queue(t).Enqueue(ctx, tc.kind, tc.payload, tc.option)
				testutil.Error(t, err, tc.sentinel, tc.text, map[string]any{"id": "main", "kind": tc.kind})
			})
		}
	})

	t.Run("should fail when the broker refuses the job", func(t *testing.T) {
		e := newBrokerEnv(t, brokerOptions{})
		q := e.queue(t)
		e.mem(t).setFailPublish(func(string) error { return errors.New("boom") })
		_, err := q.Enqueue(ctx, "mail", nil)
		testutil.Error(t, err, jobs.ErrEnqueue, "unable to enqueue job: unable to enqueue job: boom",
			map[string]any{"id": "main", "kind": "mail"})
	})

	t.Run("should refuse the jobs once closed", func(t *testing.T) {
		e := newBrokerEnv(t, brokerOptions{})
		q := e.queue(t)
		testutil.NoError(t, q.Close())
		testutil.NoError(t, q.Close())
		_, err := q.Enqueue(ctx, "mail", nil)
		testutil.Error(t, err, jobs.ErrClosed, "unable to enqueue job: job queue closed",
			map[string]any{"id": "main", "kind": "mail"})
	})

	t.Run("should publish nothing when notified", func(t *testing.T) {
		e := newBrokerEnv(t, brokerOptions{})
		e.queue(t).Notify(ctx)
		testutil.Equal(t, "envelopes", e.mem(t).envelopes(t, "flam.jobs.main"), []envelope{})
	})
}

func Test_BrokerWorker_Run(t *testing.T) {
	t.Run("should run the jobs", func(t *testing.T) {
		h, ch := recorder("mail", nil)
		e := newBrokerEnv(t, brokerOptions{handlers: []flam.IJobHandler{h}})
		q := e.queue(t)
		w := q.Worker()
		testutil.Equal(t, "IsRunning()", w.IsRunning(), false)
		done := run(t, w)

		id := enqueue(t, q, "mail", map[string]int{"user": 7})
		testutil.Equal(t, "seen", receive(t, ch), seen{
			id: id, queue: "main", kind: "mail", payload: `{"user":7}`, decoded: map[string]int{"user": 7},
			attempt: 1, maxAttempts: 5, enqueuedAt: ts,
		})
		enqueue(t, q, "mail", "text")
		testutil.Equal(t, "decode error", receive(t, ch).decodeErr, true)

		stop(t, w, done)
		testutil.Equal(t, "IsRunning()", w.IsRunning(), false)
		testutil.Equal(t, "redelivered", e.mem(t).redelivered.Load(), int64(0))
		testutil.Equal(t, "logged", e.logger.count(), 0)
	})

	t.Run("should run up to the concurrency at once, with a subscription per job", func(t *testing.T) {
		release := make(chan struct{})
		var running, peak atomic.Int64
		h := &handler{kind: "mail", fn: func(context.Context, flam.IJob) error {
			n := running.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			<-release
			running.Add(-1)
			return nil
		}}
		e := newBrokerEnv(t, brokerOptions{queue: container.Bag{broker.ConfigFieldConcurrency: 3}, handlers: []flam.IJobHandler{h}})
		q := e.queue(t)
		done := run(t, q.Worker())
		eventually(t, "subscribed", func() bool { return e.mem(t).subscriptions.Load() == 3 })
		for range 5 {
			enqueue(t, q, "mail", nil)
		}
		eventually(t, "three running", func() bool { return running.Load() == 3 })
		close(release)
		eventually(t, "all run", func() bool { return running.Load() == 0 && len(e.mem(t).topic("flam.jobs.main")) == 0 })
		stop(t, q.Worker(), done)
		testutil.Equal(t, "peak", peak.Load(), int64(3))
		testutil.Equal(t, "subscriptions", e.mem(t).subscriptions.Load(), int64(0))
	})

	t.Run("should retry a failing job after a backoff, then publish it dead", func(t *testing.T) {
		h, ch := recorder("mail", func(n int) error { return fmt.Errorf("failure %d", n) })
		e := newBrokerEnv(t, brokerOptions{
			queue:    container.Bag{broker.ConfigFieldMaxAttempts: 3, broker.ConfigFieldBackoff: "1s", broker.ConfigFieldMaxBackoff: "3s"},
			handlers: []flam.IJobHandler{h},
		})
		q := e.queue(t)
		done := run(t, q.Worker())
		id := enqueue(t, q, "mail", nil)

		for attempt, delay := range []time.Duration{time.Second, 2 * time.Second} {
			testutil.Equal(t, "attempt", receive(t, ch).attempt, attempt+1)
			e.advance(t, 1, delay)
		}
		s := receive(t, ch)
		testutil.Equal(t, "attempt", s.attempt, 3)
		testutil.Equal(t, "id", s.id, id)
		eventually(t, "dead", func() bool { return len(e.mem(t).envelopes(t, "flam.jobs.main.dead")) == 1 })
		stop(t, q.Worker(), done)

		testutil.Equal(t, "retries", e.mem(t).envelopes(t, "flam.jobs.main")[1:], []envelope{
			{Id: id, Kind: "mail", Payload: []byte("null"), Attempt: 2, MaxAttempts: 3, EnqueuedAt: ts,
				LastError: "unable to run job: job handler failed: failure 1"},
			{Id: id, Kind: "mail", Payload: []byte("null"), Attempt: 3, MaxAttempts: 3, EnqueuedAt: ts,
				LastError: "unable to run job: job handler failed: failure 2"},
		})
		testutil.Equal(t, "dead", e.mem(t).envelopes(t, "flam.jobs.main.dead"), []envelope{
			{Id: id, Kind: "mail", Payload: []byte("null"), Attempt: 3, MaxAttempts: 3, EnqueuedAt: ts,
				LastError: "unable to run job: job handler failed: failure 3"},
		})
		warning, _ := e.logger.find("failure 1")
		testutil.Equal(t, "warning", warning, entry{
			level: flam.LogWarning, channel: jobs.LogChannel, message: "unable to run job: job handler failed: failure 1",
			ctx: map[string]any{"id": "main", "job": id, "kind": "mail", "attempt": 1},
		})
		dead, _ := e.logger.find("job dead")
		testutil.Equal(t, "dead logged", dead, entry{
			level: flam.LogError, channel: jobs.LogChannel,
			message: "unable to run job: job dead: unable to run job: job handler failed: failure 3",
			ctx:     map[string]any{"id": "main", "job": id, "kind": "mail", "attempt": 3},
		})
	})

	t.Run("should only log the dead jobs without a dead topic", func(t *testing.T) {
		e := newBrokerEnv(t, brokerOptions{queue: container.Bag{broker.ConfigFieldMaxAttempts: 1, broker.ConfigFieldDeadTopic: ""}})
		q := e.queue(t)
		done := run(t, q.Worker())
		enqueue(t, q, "other", nil)
		eventually(t, "dead", e.logged("job dead"))
		stop(t, q.Worker(), done)
		testutil.Equal(t, "dead", e.mem(t).envelopes(t, "flam.jobs.main.dead"), []envelope{})
	})

	t.Run("should fail the jobs of an unknown kind", func(t *testing.T) {
		e := newBrokerEnv(t, brokerOptions{queue: container.Bag{broker.ConfigFieldMaxAttempts: 1}})
		q := e.queue(t)
		done := run(t, q.Worker())
		enqueue(t, q, "other", nil)
		eventually(t, "dead", func() bool { return len(e.mem(t).envelopes(t, "flam.jobs.main.dead")) == 1 })
		stop(t, q.Worker(), done)
		testutil.Equal(t, "LastError", e.mem(t).envelopes(t, "flam.jobs.main.dead")[0].LastError, "unable to run job: unknown job kind")
	})

	t.Run("should fail the jobs whose handler panics", func(t *testing.T) {
		boom := errors.New("boom")
		h := &handler{kind: "mail", fn: func(context.Context, flam.IJob) error { panic(boom) }}
		e := newBrokerEnv(t, brokerOptions{queue: container.Bag{broker.ConfigFieldMaxAttempts: 1}, handlers: []flam.IJobHandler{h}})
		q := e.queue(t)
		done := run(t, q.Worker())
		enqueue(t, q, "mail", nil)
		eventually(t, "dead", e.logged("panicked: boom"))
		stop(t, q.Worker(), done)
		got, _ := e.logger.find("panicked: boom")
		testutil.Equal(t, "panic", got.ctx["panic"], any(boom))
		if !strings.Contains(got.ctx["stack"].(string), "goroutine") {
			t.Errorf("stack = %q, want a stack trace", got.ctx["stack"])
		}
	})

	t.Run("should leave the message to the broker when the retry cannot be published", func(t *testing.T) {
		// a handler that never blocks, as the broker delivers the job again
		// and again while the retry cannot be published
		h := &handler{kind: "mail", fn: func(context.Context, flam.IJob) error { return errors.New("failure") }}
		e := newBrokerEnv(t, brokerOptions{
			queue:    container.Bag{broker.ConfigFieldMaxAttempts: 2, broker.ConfigFieldBackoff: "0s", broker.ConfigFieldMaxBackoff: "0s"},
			handlers: []flam.IJobHandler{h},
		})
		q := e.queue(t)
		mem := e.mem(t)
		id := enqueue(t, q, "mail", nil)
		mem.setFailPublish(func(string) error { return errors.New("boom") })
		done := run(t, q.Worker())
		eventually(t, "logged", e.logged("unable to retry job"))
		eventually(t, "redelivered", func() bool { return mem.redelivered.Load() > 0 })
		mem.setFailPublish(nil)
		eventually(t, "dead", func() bool { return len(mem.envelopes(t, "flam.jobs.main.dead")) == 1 })
		stop(t, q.Worker(), done)

		testutil.Equal(t, "attempt", mem.envelopes(t, "flam.jobs.main.dead")[0].Attempt, 2)
		got, _ := e.logger.find("unable to retry job")
		testutil.Equal(t, "entry", got, entry{
			level: flam.LogError, channel: jobs.LogChannel, message: "unable to retry job: unable to publish job: boom",
			ctx: map[string]any{"id": "main", "job": id, "kind": "mail", "attempt": 1},
		})
	})

	t.Run("should leave the message to the broker when the dead job cannot be published", func(t *testing.T) {
		e := newBrokerEnv(t, brokerOptions{queue: container.Bag{broker.ConfigFieldMaxAttempts: 1}})
		q := e.queue(t)
		mem := e.mem(t)
		id := enqueue(t, q, "other", nil)
		mem.setFailPublish(func(topic string) error {
			if topic == "flam.jobs.main.dead" {
				return errors.New("boom")
			}
			return nil
		})
		done := run(t, q.Worker())
		eventually(t, "logged", e.logged("unable to bury job"))
		eventually(t, "redelivered", func() bool { return mem.redelivered.Load() > 0 })
		_, dead := e.logger.find("job dead")
		testutil.Equal(t, "dead logged", dead, false)
		mem.setFailPublish(nil)
		eventually(t, "dead", func() bool { return len(mem.envelopes(t, "flam.jobs.main.dead")) == 1 })
		stop(t, q.Worker(), done)

		got, _ := e.logger.find("unable to bury job")
		testutil.Equal(t, "entry", got, entry{
			level: flam.LogError, channel: jobs.LogChannel, message: "unable to bury job: unable to publish job: boom",
			ctx: map[string]any{"id": "main", "job": id, "kind": "other", "attempt": 1},
		})
	})

	t.Run("should log and drop the messages that are no job", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			payload string
			text    string
		}{
			{"not JSON", "x", "unable to decode job message: unable to decode job message: invalid character 'x' looking for beginning of value"},
			{"no envelope", "{}", "unable to decode job message: unable to decode job message: no job envelope"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				e := newBrokerEnv(t, brokerOptions{})
				q := e.queue(t)
				mem := e.mem(t)
				done := run(t, q.Worker())
				testutil.NoError(t, mem.Publish(context.Background(), "flam.jobs.main", []byte(tc.payload), nil))
				eventually(t, "logged", e.logged("unable to decode job message"))
				stop(t, q.Worker(), done)
				got, _ := e.logger.find("unable to decode job message")
				testutil.Equal(t, "entry", got, entry{
					level: flam.LogError, channel: jobs.LogChannel, message: tc.text, ctx: map[string]any{"id": "main", "message": ""},
				})
				testutil.Equal(t, "redelivered", mem.redelivered.Load(), int64(0))
			})
		}
	})

	t.Run("should wait for the jobs under way when stopping, then leave them, and the ones received meanwhile, to the broker", func(t *testing.T) {
		started := make(chan struct{})
		var calls atomic.Int64
		h := &handler{kind: "mail", fn: func(ctx context.Context, _ flam.IJob) error {
			if calls.Add(1) == 1 {
				close(started)
			}
			<-ctx.Done()
			return ctx.Err()
		}}
		e := newBrokerEnv(t, brokerOptions{queue: container.Bag{broker.ConfigFieldStopTimeout: "10s", broker.ConfigFieldMaxAttempts: 1}, handlers: []flam.IJobHandler{h}})
		q := e.queue(t)
		e.mem(t).again.Store(true)
		done := run(t, q.Worker())
		enqueue(t, q, "mail", nil)
		<-started

		testutil.NoError(t, q.Worker().Close())
		select {
		case err := <-done:
			t.Fatalf("Run returned %v before the job ended", err)
		case <-time.After(20 * time.Millisecond):
		}
		e.advance(t, 1, 10*time.Second) // the timer of the stop timeout
		testutil.NoError(t, receive(t, done))
		testutil.Equal(t, "calls", calls.Load(), int64(1)) // not run again once delivered again while stopping
		testutil.Equal(t, "left to the broker", e.mem(t).redelivered.Load() >= 2, true)
		testutil.Equal(t, "dead", e.mem(t).envelopes(t, "flam.jobs.main.dead"), []envelope{})
		testutil.Equal(t, "logged", e.logger.count(), 0)
	})

	t.Run("should leave the job waiting for its retry to the broker when stopping", func(t *testing.T) {
		h, ch := recorder("mail", func(int) error { return errors.New("failure") })
		e := newBrokerEnv(t, brokerOptions{queue: container.Bag{broker.ConfigFieldBackoff: "1h", broker.ConfigFieldMaxBackoff: "1h"}, handlers: []flam.IJobHandler{h}})
		q := e.queue(t)
		done := run(t, q.Worker())
		enqueue(t, q, "mail", nil)
		receive(t, ch)
		eventually(t, "waiting", func() bool { return e.clock.Timers() == 1 })
		stop(t, q.Worker(), done)
		testutil.Equal(t, "run again", len(ch), 0)
		testutil.Equal(t, "left to the broker", e.mem(t).redelivered.Load() > 0, true)
		testutil.Equal(t, "published", len(e.mem(t).envelopes(t, "flam.jobs.main")), 1)
	})

	t.Run("should return the error of a subscription that cannot be retried", func(t *testing.T) {
		e := newBrokerEnv(t, brokerOptions{})
		q := e.queue(t)
		e.mem(t).setSubscribeErr(fmt.Errorf("%w: gone", flambroker.ErrClosed))
		err := q.Worker().Run(context.Background())
		if !errors.Is(err, flambroker.ErrClosed) {
			t.Fatalf("Run() = %v, want ErrClosed", err)
		}
	})

	t.Run("should stop when its context is done", func(t *testing.T) {
		e := newBrokerEnv(t, brokerOptions{})
		q := e.queue(t)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- q.Worker().Run(ctx) }()
		eventually(t, "running", q.Worker().IsRunning)
		cancel()
		testutil.NoError(t, receive(t, done))
	})

	t.Run("should refuse to run twice at once", func(t *testing.T) {
		e := newBrokerEnv(t, brokerOptions{})
		w := e.queue(t).Worker()
		done := run(t, w)
		testutil.Error(t, w.Run(context.Background()), jobs.ErrRunning, "unable to run job worker: job worker running",
			map[string]any{"id": "main"})
		stop(t, w, done)
	})

	t.Run("should return at once once closed", func(t *testing.T) {
		e := newBrokerEnv(t, brokerOptions{})
		w := e.queue(t).Worker()
		testutil.NoError(t, w.Close())
		var nilCtx context.Context
		testutil.NoError(t, w.Run(nilCtx))
	})

	t.Run("should log nothing without logger", func(t *testing.T) {
		e := newBrokerEnv(t, brokerOptions{noLogger: true, queue: container.Bag{broker.ConfigFieldMaxAttempts: 1}})
		q := e.queue(t)
		done := run(t, q.Worker())
		enqueue(t, q, "other", nil)
		eventually(t, "dead", func() bool { return len(e.mem(t).envelopes(t, "flam.jobs.main.dead")) == 1 })
		stop(t, q.Worker(), done)
		testutil.Equal(t, "logged", e.logger.count(), 0)
	})
}

func Test_BrokerWorker_RedisStreams(t *testing.T) {
	t.Run("should run each job once over the redis streams broker", func(t *testing.T) {
		var runs atomic.Int64
		seenIds := make(chan string, 100)
		h := &handler{kind: "mail", fn: func(_ context.Context, job flam.IJob) error {
			runs.Add(1)
			seenIds <- job.Id()
			return nil
		}}
		e := newEnv(t, options{
			queue: container.Bag{
				factory.ConfigFieldDriver: broker.Driver, broker.ConfigFieldBroker: "streams", broker.ConfigFieldConcurrency: 2,
			},
			values: map[string]any{
				flambroker.BrokerConfigPath + ".streams": container.Bag{
					factory.ConfigFieldDriver:    brokerredis.Driver,
					brokerredis.ConfigFieldMode:  brokerredis.ModeStreams,
					brokerredis.ConfigFieldStart: brokerredis.StartAll,
					brokerredis.ConfigFieldBlock: "20ms",
				},
			},
			handlers: []flam.IJobHandler{h},
		})
		q := e.queue(t)
		ids := map[string]bool{}
		for i := range 10 {
			ids[enqueue(t, q, "mail", i)] = true
		}
		done := run(t, q.Worker())
		for range ids {
			id := receive(t, seenIds)
			if !ids[id] {
				t.Errorf("job %s ran, unknown or twice", id)
			}
			ids[id] = false
		}
		stop(t, q.Worker(), done)
		testutil.Equal(t, "runs", runs.Load(), int64(10))
	})
}
