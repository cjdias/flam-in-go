package jobs

import (
	"errors"
)

// The errors wrapped by the errors of the queues, whatever the driver, so
// that their callers can tell them apart.
var (
	// ErrNilHandler is the error wrapped by the error returned from the
	// queue creator of a driver when a handler of the [HandlerGroup] group
	// is nil.
	ErrNilHandler = errors.New("nil job handler")

	// ErrDuplicateKind is the error wrapped by the error returned from the
	// queue creator of a driver when two handlers of the [HandlerGroup]
	// group handle the same kind.
	ErrDuplicateKind = errors.New("duplicate job handler kind")

	// ErrClosed is the error wrapped by the error returned from the
	// Enqueue method of a closed queue.
	ErrClosed = errors.New("job queue closed")

	// ErrInvalidKind is the error wrapped by the error returned from the
	// Enqueue method of a queue when the kind is empty.
	ErrInvalidKind = errors.New("invalid job kind")

	// ErrInvalidOption is the error wrapped by the error returned from the
	// Enqueue method of a queue when the maximum number of attempts is
	// negative.
	ErrInvalidOption = errors.New("invalid job option")

	// ErrUnsupportedOption is the error wrapped by the error returned from
	// the Enqueue method of a queue when an option is one its driver
	// cannot honour, as told by the documentation of the driver.
	ErrUnsupportedOption = errors.New("unsupported job option")

	// ErrEncode is the error wrapped, along with the error of the encoder,
	// by the error returned from the Enqueue method of a queue when the
	// payload cannot be encoded.
	ErrEncode = errors.New("unable to encode job payload")

	// ErrEnqueue is the error wrapped, along with the error of the backend
	// of the driver, by the error returned from the Enqueue method of a
	// queue when the job cannot be stored or published.
	ErrEnqueue = errors.New("unable to enqueue job")

	// ErrRunning is the error wrapped by the error returned from the Run
	// method of the worker of a queue when it runs already.
	ErrRunning = errors.New("job worker running")

	// ErrUnknownKind is the error wrapped by the error failing the attempt
	// of a job of a kind no handler handles.
	ErrUnknownKind = errors.New("unknown job kind")

	// ErrHandler is the error wrapped, along with the error of the
	// handler, by the error failing the attempt of a job whose handler
	// returned an error.
	ErrHandler = errors.New("job handler failed")

	// ErrHandlerPanic is the error wrapped, joined with the panic value
	// when it is an error, by the error failing the attempt of a job whose
	// handler panicked.
	ErrHandlerPanic = errors.New("job handler panicked")

	// ErrDead is the error wrapped by the error a worker logs when a job
	// runs out of attempts.
	ErrDead = errors.New("job dead")
)
