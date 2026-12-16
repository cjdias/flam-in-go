package ratelimit

import (
	"errors"
)

// The errors wrapped by the errors of the stores, whatever the driver, so
// that their callers can tell them apart.
var (
	// ErrInvalidKey is the error wrapped by the error returned from the
	// Take method of a store when the key is empty.
	ErrInvalidKey = errors.New("invalid rate limit key")

	// ErrInvalidLimit is the error wrapped by the error returned from the
	// Take method of a store when the rate of the limit is not a finite
	// number over 0, or its burst is less than 1.
	ErrInvalidLimit = errors.New("invalid rate limit")

	// ErrStorage is the error wrapped, along with the error of the
	// backend, by the error returned from the Take method of a store when
	// the backend fails, as when the context given is done while it is
	// reached.
	ErrStorage = errors.New("rate limit storage failure")
)
