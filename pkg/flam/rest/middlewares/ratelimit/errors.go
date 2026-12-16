package ratelimit

import (
	"errors"
	"fmt"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

var (
	// ErrInvalidField is the error wrapped by the error returned from the
	// creator when a field of the middleware configuration, or its
	// default, does not hold a value of the expected type: a finite rate
	// over 0, refilling a bucket in at most
	// [github.com/cjdias/flam-in-go/pkg/flam/ratelimit.MaxRefill], a burst
	// of 1 or more, a non-empty store id, a fail open bool, a trusted proxy
	// header string and an IPv6 prefix length from 0 to 128.
	ErrInvalidField = errors.New("invalid ratelimit rest middleware field")

	// ErrNoFactory is the error wrapped by the error returned from the
	// creator when the container provides no
	// [flam.IRateLimitStoreFactory], as the bundle of
	// [github.com/cjdias/flam-in-go/pkg/flam/ratelimit] is not registered.
	ErrNoFactory = errors.New("no rate limit store factory")

	// ErrStoreUnavailable is the error wrapped, along with the error of
	// the store factory, by the error returned from the creator when the
	// store of the middleware cannot be taken.
	ErrStoreUnavailable = errors.New("unable to get ratelimit rest middleware store")

	// ErrRateLimited is the error of the 429 envelope answering a request
	// finding the bucket of its client empty.
	ErrRateLimited = errors.New("rate limit exceeded")

	// ErrStore is the error of the 503 envelope answering a request when
	// the store fails, unless the middleware fails open.
	ErrStore = errors.New("rate limit store unavailable")
)

// newErrInvalidField returns the error wrapping ErrInvalidField with the
// message and the ErrorFieldID and ErrorFieldField context fields.
func newErrInvalidField(
	message string,
	id string,
	field string,
) *flam.Error {
	return flam.NewWrappedError(ErrInvalidField, message).
		With(ErrorFieldID, id).
		With(ErrorFieldField, field)
}

// newErrNoFactory returns the error wrapping ErrNoFactory with the message
// and the ErrorFieldID and ErrorFieldStore context fields.
func newErrNoFactory(
	message string,
	id string,
	store string,
) *flam.Error {
	return flam.NewWrappedError(ErrNoFactory, message).
		With(ErrorFieldID, id).
		With(ErrorFieldStore, store)
}

// newErrStoreUnavailable returns the error wrapping ErrStoreUnavailable,
// joined with the cause, with the message and the ErrorFieldID and
// ErrorFieldStore context fields.
func newErrStoreUnavailable(
	message string,
	id string,
	store string,
	cause error,
) *flam.Error {
	return flam.NewWrappedError(fmt.Errorf("%w: %w", ErrStoreUnavailable, cause), message).
		With(ErrorFieldID, id).
		With(ErrorFieldStore, store)
}
