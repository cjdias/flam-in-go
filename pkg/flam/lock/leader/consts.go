package leader

import "time"

// LogChannel is the channel of the entries the processes log, when given
// a logger with [WithLogger].
const LogChannel = "flam.lock.leader"

// Defaults of the backoff of a process, unless set with [WithBackoff].
const (
	// DefaultBackoff is the delay a process waits before campaigning again
	// after a first error of the locker in a row, doubled at each of the
	// following ones, or after its function gave the leadership up.
	DefaultBackoff = 100 * time.Millisecond

	// DefaultMaxBackoff is the maximum of the doubled delays of
	// [DefaultBackoff].
	DefaultMaxBackoff = 10 * time.Second
)

// Context fields of the [*flam.Error] values returned by the leader
// package.
const (
	// ErrorFieldID holds the id of the process.
	ErrorFieldID = "id"

	// ErrorFieldKey holds the key the process campaigns for.
	ErrorFieldKey = "key"

	// ErrorFieldOption holds the name of an invalid option of
	// [NewProcess]: "clock", "logger" or "backoff".
	ErrorFieldOption = "option"
)

// LogFieldAttempt is the context field of the entries logged on
// LogChannel holding the number of the errors of the locker in a row, from
// 1, along with ErrorFieldID and ErrorFieldKey.
const LogFieldAttempt = "attempt"
