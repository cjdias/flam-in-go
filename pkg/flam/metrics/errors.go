package metrics

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrNilCollector is the error wrapped by the error of the container
	// when a collector of the [CollectorGroup] group is nil.
	ErrNilCollector = errors.New("nil metrics collector")

	// ErrRegister is the error wrapped, along with the error of the
	// registry, by the error of the container when a collector of the
	// [CollectorGroup] group cannot be registered, such as when its
	// metrics are those of another collector.
	ErrRegister = errors.New("unable to register metrics collector")
)

// newErrNilCollector returns the error wrapping ErrNilCollector with the
// message and the ErrorFieldCollector context field holding the type of
// the collector.
func newErrNilCollector(
	message string,
	collector any,
) *flam.Error {
	return flam.NewWrappedError(ErrNilCollector, message).
		With(ErrorFieldCollector, fmt.Sprintf("%T", collector))
}

// newErrRegister returns the error wrapping ErrRegister, joined with the
// cause, with the message and the ErrorFieldCollector context field
// holding the type of the collector.
func newErrRegister(
	message string,
	collector any,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrRegister, cause), message).
		With(ErrorFieldCollector, fmt.Sprintf("%T", collector))
}
