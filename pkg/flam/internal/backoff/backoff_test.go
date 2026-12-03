package backoff

import (
	"math"
	"testing"
	"time"
)

// The test lives next to the package, unlike the other tests of flam,
// since an internal package cannot be imported from the tests directory.

// delayCase is a scenario of Delay.
type delayCase struct {
	name    string
	base    time.Duration
	maximum time.Duration
	attempt int
	want    time.Duration
}

func Test_Delay(t *testing.T) {
	t.Run("should double the base on every attempt", func(t *testing.T) {
		runDelayCases(t, []delayCase{
			{"first attempt", time.Second, time.Minute, 1, time.Second},
			{"attempt before the first", time.Second, time.Minute, 0, time.Second},
			{"second attempt", time.Second, time.Minute, 2, 2 * time.Second},
			{"third attempt", time.Second, time.Minute, 3, 4 * time.Second},
		})
	})

	t.Run("should cap the delay at the maximum", func(t *testing.T) {
		runDelayCases(t, []delayCase{
			{"capped", time.Second, 3 * time.Second, 3, 3 * time.Second},
			{"doubled to exactly the max", time.Second, 2 * time.Second, 2, 2 * time.Second},
			{"base at the max", time.Second, time.Second, 5, time.Second},
			{"base over the max", 2 * time.Second, time.Second, 1, time.Second},
		})
	})

	t.Run("should not overflow", func(t *testing.T) {
		runDelayCases(t, []delayCase{
			{"many attempts", time.Nanosecond, time.Duration(math.MaxInt64), math.MaxInt, time.Duration(math.MaxInt64)},
			{"max over the half of int64", time.Duration(math.MaxInt64/2 + 1), time.Duration(math.MaxInt64), 2, time.Duration(math.MaxInt64)},
		})
	})
}

// runDelayCases runs every case in its own subtest.
func runDelayCases(t *testing.T, cases []delayCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Delay(tc.base, tc.maximum, tc.attempt); got != tc.want {
				t.Errorf("Delay() = %v, want %v", got, tc.want)
			}
		})
	}
}
