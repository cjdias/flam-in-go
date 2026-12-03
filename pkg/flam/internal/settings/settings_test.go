package settings

import (
	"testing"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
)

// The test lives next to the package, unlike the other tests of flam,
// since an internal package cannot be imported from the tests directory.

// config is a configuration of the values of its bag.
type config struct {
	flam.IConfig

	values container.Bag
}

func (c config) Has(path string) bool { return c.values.Has(path) }

func (c config) Get(path string, def ...any) any { return c.values.Get(path, def...) }

// equal fails the test when got is not want.
func equal[T comparable](t *testing.T, name string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

func Test_Field(t *testing.T) {
	t.Run("should read the field, then the default path, then the built-in value", func(t *testing.T) {
		cfg := config{values: container.Bag{"defaults": container.Bag{"a": "default"}}}
		for _, tc := range []struct {
			name        string
			bag         container.Bag
			defaultPath string
			want        any
		}{
			{"field", container.Bag{"a": "field"}, "defaults.a", "field"},
			{"nil field", container.Bag{"a": nil}, "defaults.a", nil},
			{"default", container.Bag{}, "defaults.a", "default"},
			{"built-in", container.Bag{}, "defaults.b", "built-in"},
			{"no default path", container.Bag{}, "", "built-in"},
			{"field, no default path", container.Bag{"a": 1}, "", 1},
		} {
			t.Run(tc.name, func(t *testing.T) {
				equal(t, "Field()", Field(cfg, tc.bag, "a", tc.defaultPath, "built-in"), tc.want)
			})
		}
	})
}

func Test_Duration(t *testing.T) {
	t.Run("should accept a non-negative duration or duration text", func(t *testing.T) {
		runDurationCases(t, []durationCase{
			{"duration", time.Second, time.Second, true},
			{"zero", time.Duration(0), 0, true},
			{"text", "1m", time.Minute, true},
		})
	})

	t.Run("should refuse a negative duration and return it", func(t *testing.T) {
		runDurationCases(t, []durationCase{
			{"negative duration", -time.Second, -time.Second, false},
			{"negative text", "-1s", -time.Second, false},
		})
	})

	t.Run("should refuse any other value and return -1", func(t *testing.T) {
		runDurationCases(t, []durationCase{
			{"invalid text", "soon", -1, false},
			{"number", 1, -1, false},
			{"nil", nil, -1, false},
		})
	})
}

func Test_Strings(t *testing.T) {
	t.Run("should accept nil or a list of strings", func(t *testing.T) {
		runStringsCases(t, []stringsCase{
			{"nil", nil, nil, true},
			{"strings", []string{"a", "b"}, []string{"a", "b"}, true},
			{"any", []any{"a", "b"}, []string{"a", "b"}, true},
			{"empty any", []any{}, []string{}, true},
		})
	})

	t.Run("should refuse any other value", func(t *testing.T) {
		runStringsCases(t, []stringsCase{
			{"any non string", []any{"a", 1}, nil, false},
			{"string", "a", nil, false},
			{"ints", []int{1}, nil, false},
		})
	})
}

// durationCase is a scenario of Duration.
type durationCase struct {
	name  string
	value any
	want  time.Duration
	ok    bool
}

// runDurationCases runs every case in its own subtest.
func runDurationCases(t *testing.T, cases []durationCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, ok := Duration(tc.value)
			equal(t, "duration", d, tc.want)
			equal(t, "ok", ok, tc.ok)
		})
	}
}

// stringsCase is a scenario of Strings.
type stringsCase struct {
	name  string
	value any
	want  []string
	ok    bool
}

// runStringsCases runs every case in its own subtest.
func runStringsCases(t *testing.T, cases []stringsCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := Strings(tc.value)
			equal(t, "ok", ok, tc.ok)
			equal(t, "len", len(got), len(tc.want))
			equal(t, "nil", got == nil, tc.want == nil)
			for i := range tc.want {
				equal(t, "item", got[i], tc.want[i])
			}
		})
	}
}
