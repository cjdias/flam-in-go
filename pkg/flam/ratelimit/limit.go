package ratelimit

import (
	"math"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// IsValid reports whether the stores take tokens under the limit: a
// finite rate over 0, a burst of 1 or more, and a refill, the burst times
// the interval between two tokens, of at most [MaxRefill], the interval
// being one over the rate rounded up to the microsecond, the resolution
// of the stores.
func IsValid(
	limit flam.RateLimit,
) bool {
	if !(limit.Rate > 0) || math.IsInf(limit.Rate, 1) || limit.Burst < 1 {
		return false
	}
	return float64(limit.Burst)*math.Ceil(1e6/limit.Rate) <= float64(MaxRefill.Microseconds())
}
