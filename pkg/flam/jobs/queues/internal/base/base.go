package base

import (
	"context"
	"encoding/json"
	"runtime/debug"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// Prepare returns the options of the job of the kind enqueued on the queue
// of the id, closed or not, and the JSON encoding of its payload, failing
// with the error wrapping jobs.ErrClosed, jobs.ErrInvalidKind,
// jobs.ErrInvalidOption or jobs.ErrEncode. The nil options are skipped.
func Prepare(
	id string,
	closed bool,
	kind string,
	payload any,
	opts []flam.JobOption,
) (flam.JobOptions, []byte, *flam.Error) {
	options := flam.JobOptions{}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}
	switch {
	case closed:
		return options, nil, newErrClosed(EnqueueMessage, id, kind)
	case kind == "":
		return options, nil, newErrInvalidKind(EnqueueMessage, id, kind)
	case options.MaxAttempts < 0:
		return options, nil, newErrInvalidOption(EnqueueMessage, id, kind)
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return options, nil, newErrEncode(EnqueueMessage, id, kind, err)
	}
	return options, encoded, nil
}

// HandlersByKind returns the handlers by kind, for the queue of the id,
// failing with the error wrapping jobs.ErrNilHandler or
// jobs.ErrDuplicateKind.
func HandlersByKind(
	id string,
	list []flam.IJobHandler,
) (map[string]flam.IJobHandler, *flam.Error) {
	handlers := make(map[string]flam.IJobHandler, len(list))
	for _, h := range list {
		if h == nil {
			return nil, newErrNilHandler(CreateMessage, id)
		}
		kind := h.Kind()
		if _, ok := handlers[kind]; ok {
			return nil, newErrDuplicateKind(CreateMessage, id, kind)
		}
		handlers[kind] = h
	}
	return handlers, nil
}

// Handle calls the handler of the kind of the job, returning the error
// failing the attempt, if any: the one wrapping jobs.ErrHandler with the
// error the handler returned, the one wrapping jobs.ErrHandlerPanic when
// it panicked, or the one wrapping jobs.ErrUnknownKind when no handler
// handles the kind.
func Handle(
	ctx context.Context,
	handlers map[string]flam.IJobHandler,
	j flam.IJob,
) (err *flam.Error) {
	h, ok := handlers[j.Kind()]
	if !ok {
		return newErrUnknownKind(ExecuteMessage, j)
	}
	defer func() {
		if r := recover(); r != nil {
			cause, _ := r.(error)
			err = newErrHandlerPanic(ExecuteMessage, j, r, string(debug.Stack()), cause)
		}
	}()
	if e := h.Handle(ctx, j); e != nil {
		return newErrHandler(ExecuteMessage, j, e)
	}
	return nil
}

// DeadError returns the error wrapping jobs.ErrDead of the job made dead
// by the error, carrying the context of the error, such as the panic of
// the handler.
func DeadError(
	j flam.IJob,
	err *flam.Error,
) *flam.Error {
	dead := newErrDead(ExecuteMessage, j, err)
	for field, value := range err.Context() {
		dead = dead.With(field, value)
	}
	return dead
}
