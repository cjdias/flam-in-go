package broker

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/backoff"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/value"
)

// ProcessOption configures a process of [NewProcess].
type ProcessOption func(o *processOptions)

// WithClock makes the process wait between its subscriptions, and time
// them, with the clock, such as the [flam.IClock] of the container,
// instead of the system clock, a nil clock being ignored.
func WithClock(
	clock flam.IClock,
) ProcessOption {
	return func(o *processOptions) {
		if !value.IsNil(clock) {
			o.clock = clock
		}
	}
}

// WithLogger makes the process signal the failures of its subscriptions
// to the logger, on [LogChannel], a nil logger being ignored.
func WithLogger(
	logger flam.ILogger,
) ProcessOption {
	return func(o *processOptions) {
		if !value.IsNil(logger) {
			o.logger = logger
		}
	}
}

// WithBackoff sets the wait of the process before subscribing again after
// a first failure, doubled after each next one up to the maximum, a value
// of 0 or less taking its default, [DefaultProcessBackoff] and
// [DefaultProcessMaxBackoff], and a maximum shorter than the wait being
// the wait.
func WithBackoff(
	wait time.Duration,
	maximum time.Duration,
) ProcessOption {
	return func(o *processOptions) {
		if wait > 0 {
			o.backoff = wait
		}
		if maximum > 0 {
			o.maxBackoff = maximum
		}
	}
}

// NewProcess returns the [flam.IWatchdogProcess] of the id, subscribing
// the handler to the topic of the broker while it runs, so that the kennel
// of [github.com/cjdias/flam-in-go/pkg/flam/watchdog] runs a long-lived
// subscription as it runs the servers. Provide it in the
// [github.com/cjdias/flam-in-go/pkg/flam/watchdog.ProcessGroup] group,
// taking the broker from the [flam.IBrokerFactory]:
//
//	app.Provide(func(brokers flam.IBrokerFactory, clock flam.IClock, logger flam.ILogger) (flam.IWatchdogProcess, error) {
//		b, err := brokers.Get("events")
//		if err != nil {
//			return nil, err
//		}
//		return broker.NewProcess("orders", b, "orders.created", handleOrder,
//			broker.WithClock(clock), broker.WithLogger(logger))
//	}, dig.Group(watchdog.ProcessGroup))
//
// Its Run subscribes, then waits until its context is done, the process
// is closed or the subscription ends, and closes the subscription. As the
// kennel runs a process again only once it panicked, a transient failure
// of the backend, such as a failover, must not end it: when Subscribe
// fails, or the subscription ends with an error, Run signals the error to
// the logger of [WithLogger], if any, and subscribes again after the wait
// of [WithBackoff], doubled after each next failure up to its maximum,
// the first wait coming back once a subscription ran for the maximum at
// least. Run returns nil once its context is done or the process is
// closed, along with the error of the Close method of the subscription
// under way, if any. It returns at once the errors no new subscription can
// cure, the ones of Subscribe wrapping ErrClosed, as when the broker
// closed, ErrInvalidTopic or ErrNilHandler, and ends, along with the
// error of its Close, once a subscription ends without error, as when its
// broker closed it. It fails with ErrRunning when the process runs
// already, and returns at once once the process is closed. Closing the
// process does not close the broker, which its factory owns.
//
// NewProcess fails with ErrNilBroker or ErrNilHandler, holding the id and
// the topic.
func NewProcess(
	id string,
	b flam.IBroker,
	topic string,
	handler flam.BrokerHandler,
	opts ...ProcessOption,
) (flam.IWatchdogProcess, error) {
	switch {
	case b == nil:
		return nil, newErrNilBrokerProcess(processNewMessage, id, topic)
	case handler == nil:
		return nil, newErrNilHandlerProcess(processNewMessage, id, topic)
	}
	o := processOptions{backoff: DefaultProcessBackoff, maxBackoff: DefaultProcessMaxBackoff}
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	o.maxBackoff = max(o.maxBackoff, o.backoff)
	return &process{
		id:      id,
		broker:  b,
		topic:   topic,
		handler: handler,
		options: o,
		stop:    make(chan struct{}),
	}, nil
}

// process is the [flam.IWatchdogProcess] returned by [NewProcess].
type process struct {
	id      string
	broker  flam.IBroker
	topic   string
	handler flam.BrokerHandler
	options processOptions

	stop    chan struct{}
	mu      sync.Mutex
	running bool
	closed  bool
}

func (p *process) Id() string {
	return p.id
}

func (p *process) IsRunning() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

// Run subscribes the handler to the topic, again after each failure,
// until the context is done or the process is closed. A nil context never
// ends.
func (p *process) Run(
	ctx context.Context,
) error {
	if ctx == nil {
		ctx = context.Background()
	}

	p.mu.Lock()
	switch {
	case p.closed:
		p.mu.Unlock()
		return nil
	case p.running:
		p.mu.Unlock()
		return newErrRunning(processRunMessage, p.id, p.topic)
	}
	p.running = true
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.running = false
		p.mu.Unlock()
	}()

	for attempt := 0; ; {
		sub, err := p.broker.Subscribe(ctx, p.topic, p.handler)
		if err != nil {
			if p.stopped(ctx) {
				return nil
			}
			if errors.Is(err, ErrClosed) || errors.Is(err, ErrInvalidTopic) || errors.Is(err, ErrNilHandler) {
				return err
			}
		} else {
			started := p.options.now()
			select {
			case <-ctx.Done():
			case <-p.stop:
			case <-sub.Done():
			}
			closeErr := sub.Close()
			err = sub.Err()
			if p.stopped(ctx) || err == nil {
				return errors.Join(err, closeErr)
			}
			if p.options.since(started) >= p.options.maxBackoff {
				attempt = 0 // a healthy run
			}
		}
		attempt++
		delay := backoff.Delay(p.options.backoff, p.options.maxBackoff, attempt)
		p.log(err, attempt, delay)
		if !p.wait(ctx, delay) {
			return nil
		}
	}
}

// Close stops the process, making a Run under way close its subscription
// and return, and the later ones return at once.
func (p *process) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.closed = true
		close(p.stop)
	}
	return nil
}

// Messages of the errors returned by NewProcess and Run, and of the
// entries signaled by Run.
const (
	processNewMessage   = "unable to create broker process"
	processRunMessage   = "unable to run broker process"
	processRetryMessage = "broker process subscription failed, subscribing again"
)

// stopped tells whether the context is done or the process is closed.
func (p *process) stopped(
	ctx context.Context,
) bool {
	select {
	case <-ctx.Done():
		return true
	case <-p.stop:
		return true
	default:
		return false
	}
}

// wait waits for the delay, returning true, or until the context is done
// or the process is closed, returning false.
func (p *process) wait(
	ctx context.Context,
	delay time.Duration,
) bool {
	var expired <-chan time.Time
	if p.options.clock != nil {
		timer := p.options.clock.NewTimer(delay)
		defer timer.Stop()
		expired = timer.C()
	} else {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		expired = timer.C
	}
	select {
	case <-ctx.Done():
		return false
	case <-p.stop:
		return false
	case <-expired:
		return true
	}
}

// log signals the failure of the subscription, followed by the attempt
// and the wait before the next one, to the logger, if any.
func (p *process) log(
	err error,
	attempt int,
	delay time.Duration,
) {
	if p.options.logger == nil {
		return
	}
	p.options.logger.Signal(flam.LogError, LogChannel, processRetryMessage, container.Bag{
		ContextFieldID:      p.id,
		ContextFieldTopic:   p.topic,
		ContextFieldError:   err.Error(),
		ContextFieldAttempt: attempt,
		ContextFieldDelay:   delay.String(),
	})
}

// processOptions are the options of a process.
type processOptions struct {
	clock      flam.IClock
	logger     flam.ILogger
	backoff    time.Duration
	maxBackoff time.Duration
}

// now returns the time of the clock, or of the system clock without one.
func (o *processOptions) now() time.Time {
	if o.clock != nil {
		return o.clock.Now()
	}
	return time.Now()
}

// since returns the time elapsed since t, by the clock, or by the system
// clock without one.
func (o *processOptions) since(
	t time.Time,
) time.Duration {
	if o.clock != nil {
		return o.clock.Since(t)
	}
	return time.Since(t)
}
