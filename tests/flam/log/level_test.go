package log

import (
	"testing"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

func Test_LogLevel(t *testing.T) {
	levels := []struct {
		level flam.LogLevel
		name  string
	}{
		{flam.LogNone, "none"}, {flam.LogFatal, "fatal"}, {flam.LogError, "error"}, {flam.LogWarning, "warning"},
		{flam.LogNotice, "notice"}, {flam.LogInfo, "info"}, {flam.LogDebug, "debug"},
	}

	t.Run("should name the levels", func(t *testing.T) {
		for _, tc := range levels {
			t.Run(tc.name, func(t *testing.T) {
				testutil.Equal(t, "String()", tc.level.String(), tc.name)
			})
		}
	})

	t.Run("should name an unknown level none", func(t *testing.T) {
		testutil.Equal(t, "String()", flam.LogLevel(99).String(), "none")
	})

	t.Run("should not change the defaults", func(t *testing.T) {
		defaults := make([]flam.LogLevel, 1, 2)
		full := defaults[:2]
		full[1] = flam.LogError
		testutil.Equal(t, "From()", flam.LogNone.From("x", defaults...), flam.LogNone)
		testutil.Equal(t, "spare", full[1], flam.LogError)
	})

	t.Run("should resolve a level, an int or a name", func(t *testing.T) {
		for _, tc := range levels {
			t.Run(tc.name, func(t *testing.T) {
				testutil.Equal(t, "From(level)", flam.LogNone.From(tc.level, flam.LogInfo), tc.level)
				testutil.Equal(t, "From(int)", flam.LogNone.From(int(tc.level), flam.LogInfo), tc.level)
				testutil.Equal(t, "From(name)", flam.LogNone.From(tc.name, flam.LogInfo), tc.level)
			})
		}
	})

	t.Run("should resolve a name regardless of case", func(t *testing.T) {
		testutil.Equal(t, "From(\"WARNING\")", flam.LogNone.From("WARNING"), flam.LogWarning)
	})

	t.Run("should resolve any numeric value", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			value any
		}{
			{"int8", int8(3)}, {"int64", int64(3)}, {"uint", uint(3)}, {"uint8", uint8(3)}, {"float32", float32(3)},
			{"float64", 3.0}, {"numeric string", "3"}, {"padded numeric string", " 3 "},
		} {
			t.Run(tc.name, func(t *testing.T) {
				testutil.Equal(t, "From()", flam.LogNone.From(tc.value, flam.LogInfo), flam.LogWarning)
			})
		}
	})

	t.Run("should fall back for a value that is not a level", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			value any
		}{
			{"level below none", flam.LogLevel(-1)}, {"level above debug", flam.LogLevel(7)},
			{"int below none", -1}, {"int above debug", 7}, {"uint above debug", uint(7)},
			{"unknown name", "verbose"}, {"fraction", 3.5}, {"float above debug", 7.0},
			{"numeric string above debug", "7"}, {"fractional string", "2.5"}, {"nil", nil}, {"bool", true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				testutil.Equal(t, "From()", flam.LogNone.From(tc.value, flam.LogInfo, flam.LogDebug), flam.LogInfo)
				testutil.Equal(t, "From() without default", flam.LogNone.From(tc.value), flam.LogNone)
			})
		}
	})
}
