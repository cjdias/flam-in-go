package leader

import (
	"errors"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrNilLocker is the error wrapped by the error returned from
	// [NewProcess] when the locker is nil.
	ErrNilLocker = errors.New("nil leader locker")

	// ErrNilRun is the error wrapped by the error returned from
	// [NewProcess] when the function is nil.
	ErrNilRun = errors.New("nil leader function")

	// ErrInvalidKey is the error wrapped by the error returned from
	// [NewProcess] when the key is empty.
	ErrInvalidKey = errors.New("invalid leader key")

	// ErrInvalidTTL is the error wrapped by the error returned from
	// [NewProcess] when the ttl is shorter than 1ms.
	ErrInvalidTTL = errors.New("invalid leader ttl")

	// ErrRunning is the error wrapped by the error returned from the Run
	// method of a process of [NewProcess] when it runs already.
	ErrRunning = errors.New("leader process running")

	// ErrInvalidOption is the error wrapped by the error returned from
	// [NewProcess] when an option holds an invalid value.
	ErrInvalidOption = errors.New("invalid leader option")
)

// newErrNilLocker returns the error wrapping ErrNilLocker with the message
// and the ErrorFieldID and ErrorFieldKey context fields.
func newErrNilLocker(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilLocker, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key)
}

// newErrNilRun returns the error wrapping ErrNilRun with the message and the
// ErrorFieldID and ErrorFieldKey context fields.
func newErrNilRun(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilRun, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key)
}

// newErrInvalidKey returns the error wrapping ErrInvalidKey with the message
// and the ErrorFieldID and ErrorFieldKey context fields.
func newErrInvalidKey(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidKey, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key)
}

// newErrInvalidTTL returns the error wrapping ErrInvalidTTL with the message
// and the ErrorFieldID and ErrorFieldKey context fields.
func newErrInvalidTTL(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidTTL, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key)
}

// newErrRunning returns the error wrapping ErrRunning with the message and
// the ErrorFieldID and ErrorFieldKey context fields.
func newErrRunning(
	message string,
	id string,
	key string,
) *flam.Error {
	return flam.NewWrappedError(ErrRunning, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key)
}

// newErrInvalidOption returns the error wrapping ErrInvalidOption with the
// message and the ErrorFieldID, ErrorFieldKey and ErrorFieldOption context
// fields.
func newErrInvalidOption(
	message string,
	id string,
	key string,
	option string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidOption, message).
		With(ErrorFieldID, id).
		With(ErrorFieldKey, key).
		With(ErrorFieldOption, option)
}
