package base

import (
	"math"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit"
)

// Bucket is the form of a [flam.RateLimit] of the generic cell rate
// algorithm, which holds a bucket as the time it is full again. Its times
// are whole microseconds, the resolution every driver stores, so that the
// drivers agree on every take.
type Bucket struct {
	// Interval is the time a token takes to be put back, one over the
	// rate rounded up to the microsecond, so that a rate over a million
	// tokens per second is taken as a million.
	Interval time.Duration

	// Tolerance is the time the full time of a bucket may be ahead of now
	// while a token is left, the burst less one intervals.
	Tolerance time.Duration
}

// NewBucket returns the bucket of the limit, and whether the limit is
// valid, as told by [ratelimit.IsValid].
func NewBucket(
	limit flam.RateLimit,
) (Bucket, bool) {
	if !ratelimit.IsValid(limit) {
		return Bucket{}, false
	}
	interval := time.Duration(math.Ceil(1e6/limit.Rate)) * time.Microsecond
	return Bucket{Interval: interval, Tolerance: time.Duration(limit.Burst-1) * interval}, true
}

// Take takes a token at now from the bucket full again at full, the zero
// time, or any time before now, being a full bucket. It returns the time
// the bucket is full again after the take and true when there was a token,
// or else full, false and the time until there is one.
func (b Bucket) Take(
	full time.Time,
	now time.Time,
) (time.Time, bool, time.Duration) {
	ahead := max(full.Sub(now), 0)
	if ahead > b.Tolerance {
		return full, false, ahead - b.Tolerance
	}
	return now.Add(ahead + b.Interval), true, 0
}
