// Package periodic holds the trigger the bundles run a task with at a
// period read from the configuration, restarted when the period changes,
// such as the log flusher and the config reloader.
package periodic

import (
	"sync"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// Options are the parameters of a [Trigger].
type Options struct {
	// ID is the id of the trigger, and of the configuration observer of
	// the period.
	ID string

	// Path is the configuration path of the period, a time.Duration or a
	// string such as "1s", read as the Duration getter of the
	// configuration does.
	Path string

	// Default is the period taken when the path holds no period.
	Default time.Duration

	// BootMessage is the message of the errors returned by Boot, and
	// ObserveMessage the one of the errors given to OnObserveError.
	BootMessage    string
	ObserveMessage string

	// Callback is run at each period, and OnError, unless nil, is given
	// the errors it returns.
	Callback flam.TriggerCallback
	OnError  flam.TriggerErrorHandler

	// OnObserveError, unless nil, is given the error of the restart of
	// the trigger when the period changes, which nobody waits for.
	OnObserveError func(err error)

	// Wrap returns the error wrapping the error of the observer
	// registration or of the trigger creation with the message.
	Wrap func(message string, err error) *flam.Error

	// MissingFactory returns the error of a positive period when no
	// trigger factory is provided, with the message.
	MissingFactory func(message string, period time.Duration) *flam.Error
}

// New returns the trigger running the callback of the options at the
// period stored in the configuration, with a recurring trigger of the
// factory, which may be nil when no trigger factory is provided.
func New(
	config flam.IConfig,
	triggers flam.ITriggerFactory,
	options Options,
) *Trigger {
	return &Trigger{
		config:   config,
		triggers: triggers,
		options:  options,
	}
}

// Trigger runs a callback at the period stored in the configuration, with
// a recurring [flam.ITrigger] restarted when the period changes.
type Trigger struct {
	config   flam.IConfig
	triggers flam.ITriggerFactory
	options  Options

	mu        sync.Mutex // guards observing, closed and trigger
	observing bool       // whether Boot added the observer
	closed    bool
	trigger   flam.ITrigger // the running one, or nil
}

// Boot observes the period, with an observer of the id of the options,
// then starts the trigger when the period is positive. It fails with the
// error of AddObserver, the MissingFactory error when the period is
// positive and no trigger factory is provided, or the error of the
// trigger creation, in which case it removes the observer. Booting a
// closed trigger does nothing.
func (t *Trigger) Boot() error {
	// the observer is added holding the trigger, so that Close, once
	// started, removes it or prevents it
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	if err := t.config.AddObserver(t.options.ID, t.options.Path, t.observe); err != nil {
		t.mu.Unlock()
		return t.options.Wrap(t.options.BootMessage, err)
	}
	t.observing = true
	t.mu.Unlock()

	if err := t.restart(t.options.BootMessage); err != nil {
		t.mu.Lock()
		t.observing = false
		t.mu.Unlock()
		_ = t.config.RemoveObserver(t.options.ID) // added above, unless by Close meanwhile
		return err
	}
	return nil
}

// Close stops the trigger and removes the observer of the period added by
// Boot, after which a change of the period starts nothing. It returns the
// error of the trigger Close. Closing a trigger never booted, or closed
// already, does nothing more.
func (t *Trigger) Close() error {
	t.mu.Lock()
	t.closed = true
	trigger, observing := t.trigger, t.observing
	t.trigger, t.observing = nil, false
	t.mu.Unlock()

	var err error
	if trigger != nil {
		err = trigger.Close()
	}
	if observing {
		_ = t.config.RemoveObserver(t.options.ID) // added by Boot
	}
	return err
}

// IsClosed reports whether the trigger is closed.
func (t *Trigger) IsClosed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.closed
}

// observe is the observer of the period: it restarts the trigger at the
// new period, giving a failure, which leaves no trigger running, to
// OnObserveError, unless nil.
func (t *Trigger) observe(
	_, _ any,
) {
	if err := t.restart(t.options.ObserveMessage); err != nil && t.options.OnObserveError != nil {
		t.options.OnObserveError(err)
	}
}

// restart reads the period from the configuration, as the Duration getter
// does, and replaces the trigger with one of that period, or with none
// when it is not positive. It keeps the trigger when its period is the
// same, and does nothing once closed.
func (t *Trigger) restart(
	message string,
) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.closed {
		return nil
	}
	period := max(t.config.Duration(t.options.Path, t.options.Default), 0)
	if t.trigger != nil {
		if t.trigger.IsRunning() && t.trigger.Delay() == period {
			return nil
		}
		_ = t.trigger.Close() // always nil, and the trigger is gone anyway
		t.trigger = nil
	}
	if period == time.Duration(0) {
		return nil
	}

	if t.triggers == nil {
		return t.options.MissingFactory(message, period)
	}
	var onError []flam.TriggerErrorHandler
	if t.options.OnError != nil {
		onError = append(onError, t.options.OnError)
	}
	trigger, err := t.triggers.NewRecurring(t.options.ID, period, t.options.Callback, onError...)
	if err != nil {
		return t.options.Wrap(message, err)
	}
	t.trigger = trigger
	return nil
}
