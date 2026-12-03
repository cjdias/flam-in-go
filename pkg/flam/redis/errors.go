package redis

import (
	"errors"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// ErrNilClient is the error wrapped by the error returned from
// [NewConnection] when the client is nil.
var ErrNilClient = errors.New("nil redis client")

// newErrNilClient returns the error wrapping ErrNilClient with the message
// and the ErrorFieldID context field.
func newErrNilClient(
	message string,
	id string,
) *flam.Error {
	return flam.NewWrappedError(ErrNilClient, message).
		With(ErrorFieldID, id)
}
