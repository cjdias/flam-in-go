// Package poller holds the parts shared by the flam processes polling a
// database table for rows to claim under a lease, such as the job workers
// and the outbox relays: the run state of the process, its stop timeout,
// its periodic cleanup, the recording of the outcome of a claimed row,
// its logging and the reading of its configuration.
package poller

import (
	"context"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/settings"
)

// Status is the outcome of [Poller.Begin].
type Status int

// Outcomes of [Poller.Begin].
const (
	// Started is the status of a run begun.
	Started Status = iota

	// Closed is the status of a poller closed, which runs no more.
	Closed

	// Running is the status of a poller running already.
	Running
)

// Poller is the run state of a polling process, which runs once at a
// time until closed.
type Poller struct {
	clock       flam.IClock
	logger      flam.ILogger // nil without logger
	channel     string
	stopTimeout time.Duration

	stop chan struct{} // closed by Close

	mu      sync.Mutex
	running bool
	closed  bool

	lastCleanup time.Time // read and written by the run loop only
}

// New returns the poller reading the time from the clock, logging on the
// channel of the logger, which may be nil, and making the work context of
// its runs done once the stop timeout elapses after they are stopped.
func New(
	clock flam.IClock,
	logger flam.ILogger,
	channel string,
	stopTimeout time.Duration,
) *Poller {
	return &Poller{
		clock:       clock,
		logger:      logger,
		channel:     channel,
		stopTimeout: stopTimeout,
		stop:        make(chan struct{}),
	}
}

// IsRunning tells whether a run is under way.
func (p *Poller) IsRunning() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

// Close stops the run under way, if any, and makes the later ones return
// [Closed]. Calling it again is a no-op.
func (p *Poller) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.closed = true
		close(p.stop)
	}
}

// Begin begins a run of the context, a nil one never ending, returning it
// along with [Started], or returns nil along with [Closed] once the poller
// is closed, or [Running] while another run is under way. The caller ends
// the run it begun with [Run.End].
func (p *Poller) Begin(
	ctx context.Context,
) (*Run, Status) {
	if ctx == nil {
		ctx = context.Background()
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.closed:
		return nil, Closed
	case p.running:
		return nil, Running
	}
	p.running = true

	r := &Run{poller: p, Base: context.WithoutCancel(ctx), ended: make(chan struct{})}
	r.Ctx, r.cancel = context.WithCancel(ctx)
	r.Work, r.cancelWork = context.WithCancel(r.Base)
	go r.watch()
	return r, Started
}

// Now returns the time of the clock, in UTC, truncated to the microsecond
// as the databases store it.
func (p *Poller) Now() time.Time {
	return Now(p.clock)
}

// Due returns the time of the clock, and whether a cleanup of the interval
// is due at that time, recording it as done when it is. It is called by
// the run loop only.
func (p *Poller) Due(
	interval time.Duration,
) (time.Time, bool) {
	now := p.Now()
	if !p.lastCleanup.IsZero() && now.Sub(p.lastCleanup) < interval {
		return now, false
	}
	p.lastCleanup = now
	return now, true
}

// Log logs the error at the level on the channel, with its context, when
// the poller has a logger.
func (p *Poller) Log(
	level flam.LogLevel,
	err *flam.Error,
) {
	Log(p.logger, p.channel, level, err)
}

// Run is a run of a [Poller], begun by [Poller.Begin].
type Run struct {
	// Ctx is the context of the run, done once the context it was begun
	// with is done, or the poller closed.
	Ctx context.Context

	// Base is the context of the run never done, for the statements
	// recording the outcome of the work under way when it stops.
	Base context.Context

	// Work is the context of the work under way, done once the stop
	// timeout of the poller elapses after Ctx is done.
	Work context.Context

	poller     *Poller
	cancel     context.CancelFunc
	cancelWork context.CancelFunc
	ended      chan struct{} // closed by End
}

// End ends the run, making its contexts done, after which the poller can
// run again.
func (r *Run) End() {
	r.cancel()
	close(r.ended)
	r.cancelWork()

	r.poller.mu.Lock()
	r.poller.running = false
	r.poller.mu.Unlock()
}

// Now returns the time of the clock, in UTC, truncated to the microsecond
// as the databases store it.
func Now(
	clock flam.IClock,
) time.Time {
	return clock.Now().UTC().Truncate(time.Microsecond)
}

// Log logs the error at the level on the channel, with its context, when
// the logger is not nil.
func Log(
	logger flam.ILogger,
	channel string,
	level flam.LogLevel,
	err *flam.Error,
) {
	if logger != nil {
		logger.Signal(level, channel, err.Error(), container.Bag(err.Context()))
	}
}

// Record updates the row of the model and id with the values, or deletes
// it when values is nil, as long as it holds the claim token, returning
// whether the claim was lost to another process, along with the error of
// the database, if any.
func Record(
	db *gorm.DB,
	model any,
	id uint64,
	token string,
	values map[string]any,
) (bool, error) {
	db = db.Model(model).Where("id = ? AND token = ?", id, token)
	var res *gorm.DB
	if values == nil {
		res = db.Delete(model)
	} else {
		res = db.Updates(values)
	}
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 0, nil
}

// Reader reads the fields of a resource configuration, taking the
// defaults of the missing ones from the configuration, and recording the
// first invalid one in Invalid, after which it keeps reading, returning
// zero values for the invalid ones.
type Reader struct {
	Config  flam.IConfig
	Bag     flam.IBag
	Invalid string
}

// String returns the string of the field, or of its default, which may be
// empty unless nonEmpty.
func (r *Reader) String(
	field string,
	defaultPath string,
	builtIn string,
	nonEmpty bool,
) string {
	s, ok := r.value(field, defaultPath, builtIn).(string)
	r.Check(field, ok && (!nonEmpty || s != ""))
	return s
}

// OneOf returns the string of the field, or of its default, which must be
// one of the values.
func (r *Reader) OneOf(
	field string,
	defaultPath string,
	builtIn string,
	values ...string,
) string {
	s, _ := r.value(field, defaultPath, builtIn).(string)
	for _, value := range values {
		if s == value {
			return s
		}
	}
	r.Check(field, false)
	return ""
}

// Bool returns the bool of the field, or of its default.
func (r *Reader) Bool(
	field string,
	defaultPath string,
	builtIn bool,
) bool {
	b, ok := r.value(field, defaultPath, builtIn).(bool)
	r.Check(field, ok)
	return b
}

// Int returns the int of the field, or of its default, which must be min
// or more.
func (r *Reader) Int(
	field string,
	defaultPath string,
	builtIn int,
	min int,
) int {
	n, ok := r.value(field, defaultPath, builtIn).(int)
	r.Check(field, ok && n >= min)
	return n
}

// Duration returns the duration of the field, or of its default, a
// time.Duration or a string such as "10s", which must be positive when
// positive is set, and must not be negative otherwise.
func (r *Reader) Duration(
	field string,
	defaultPath string,
	builtIn time.Duration,
	positive bool,
) time.Duration {
	d, ok := settings.Duration(r.value(field, defaultPath, builtIn))
	r.Check(field, ok && (!positive || d > 0))
	return d
}

// Check records the field as invalid unless ok, and unless another one
// already is.
func (r *Reader) Check(
	field string,
	ok bool,
) {
	if !ok && r.Invalid == "" {
		r.Invalid = field
	}
}

// watch makes the context of the run done once the poller is closed, then
// its work context done once the stop timeout elapses, unless the run
// ends first.
func (r *Run) watch() {
	select {
	case <-r.poller.stop:
		r.cancel()
	case <-r.Ctx.Done():
	}

	timer := r.poller.clock.NewTimer(r.poller.stopTimeout)
	defer timer.Stop()
	select {
	case <-timer.C():
		r.cancelWork()
	case <-r.ended:
	}
}

// value returns the value of the field, or else the one stored in the
// configuration at the default path, or else the built-in default.
func (r *Reader) value(
	field string,
	defaultPath string,
	builtIn any,
) any {
	return settings.Field(r.Config, r.Bag, field, defaultPath, builtIn)
}
