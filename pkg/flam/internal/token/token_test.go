package token

import (
	"encoding/hex"
	"testing"
)

// The test lives next to the package, unlike the other tests of flam,
// since an internal package cannot be imported from the tests directory.

func Test_New(t *testing.T) {
	t.Run("should return 32 hexadecimal digits", func(t *testing.T) {
		for _, got := range []string{New(), New()} {
			if len(got) != 32 {
				t.Errorf("len(New()) = %d, want 32", len(got))
			}
			if _, err := hex.DecodeString(got); err != nil {
				t.Errorf("New() = %q, want hexadecimal digits: %v", got, err)
			}
		}
	})

	t.Run("should return a distinct token on every call", func(t *testing.T) {
		first, second := New(), New()
		if first == second {
			t.Errorf("New() = %q twice, want distinct tokens", first)
		}
	})
}
