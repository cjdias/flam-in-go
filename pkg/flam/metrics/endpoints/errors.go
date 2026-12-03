package endpoints

import (
	"errors"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrMissingGatherer is the error wrapped by the error returned from
	// the Register method of the register when the container provides no
	// Prometheus gatherer.
	ErrMissingGatherer = errors.New("metrics gatherer not provided by the container")
)

// newErrMissingGatherer returns the error wrapping ErrMissingGatherer with
// the message.
func newErrMissingGatherer(
	message string,
) *flam.Error {
	return flam.NewWrappedError(ErrMissingGatherer, message)
}
