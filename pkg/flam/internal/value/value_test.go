package value

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"unsafe"
)

// The test lives next to the package, unlike the other tests of flam,
// since an internal package cannot be imported from the tests directory.

type ptrError struct{}

func (*ptrError) Error() string { return "" }

// named types based on the nillable kinds
type (
	namedMap   map[string]any
	namedSlice []any
	namedFunc  func()
	namedChan  chan int
)

func Test_IsNil(t *testing.T) {
	var (
		nilPtr        *int
		nilMap        map[string]any
		nilSlice      []any
		nilFunc       func()
		nilChan       chan int
		nilErr        *ptrError
		nilIface      error
		nilNamedMap   namedMap
		nilNamedSlice namedSlice
		nilNamedFunc  namedFunc
		nilNamedChan  namedChan
	)

	t.Run("should report nil for the untyped nil", func(t *testing.T) {
		if !IsNil(nil) {
			t.Error("IsNil(nil) = false, want true")
		}
	})

	t.Run("should report nil for a nil interface stored in an any", func(t *testing.T) {
		if !IsNil(nilIface) {
			t.Error("IsNil(nil error) = false, want true")
		}
	})

	t.Run("should report nil for a nil value of every nillable kind held by an interface", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			v    any
		}{
			{"nil pointer", nilPtr},
			{"nil map", nilMap},
			{"nil slice", nilSlice},
			{"nil func", nilFunc},
			{"nil chan", nilChan},
			{"nil pointer as an error", error(nilErr)},
			{"nil map of a named type", nilNamedMap},
			{"nil slice of a named type", nilNamedSlice},
			{"nil func of a named type", nilNamedFunc},
			{"nil chan of a named type", nilNamedChan},
			{"nil pointer to a pointer", (**int)(nil)},
			{"nil pointer to an interface", (*error)(nil)},
			{"nil unsafe pointer", unsafe.Pointer(nil)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if !IsNil(tc.v) {
					t.Errorf("IsNil(%#v) = false, want true", tc.v)
				}
			})
		}
	})

	t.Run("should report non-nil for non-nil values of the nillable kinds", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			v    any
		}{
			{"pointer", new(int)},
			{"unsafe pointer", unsafe.Pointer(new(int))},
			{"empty map", map[string]any{}},
			{"empty slice", []any{}},
			{"zero length made slice", make([]any, 0)},
			{"func", func() {}},
			{"chan", make(chan int)},
			{"error", errors.New("e")},
			{"pointer to a nil pointer", &nilPtr},
			{"pointer to a nil interface", &nilIface},
			{"empty map of a named type", namedMap{}},
			{"slice holding a nil element", []any{nil}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if IsNil(tc.v) {
					t.Errorf("IsNil(%#v) = true, want false", tc.v)
				}
			})
		}
	})

	t.Run("should report non-nil for values of kinds that cannot be nil", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			v    any
		}{
			{"zero int", 0},
			{"zero float", 0.0},
			{"false", false},
			{"empty string", ""},
			{"zero struct", struct{}{}},
			{"struct with a nil", struct{ p *int }{}},
			{"zero array", [2]*int{}},
			{"empty array", [0]int{}},
			{"zero rune", rune(0)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if IsNil(tc.v) {
					t.Errorf("IsNil(%#v) = true, want false", tc.v)
				}
			})
		}
	})
}

func Test_Equal(t *testing.T) {
	nan := math.NaN()
	type pair struct{ A, B any }
	type point struct{ X, Y int }

	t.Run("should report equal values", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			p    pair
		}{
			{"nils", pair{nil, nil}},
			{"ints", pair{1, 1}},
			{"strings", pair{"a", "a"}},
			{"floats", pair{0.5, 0.5}},
			{"zeros of both signs", pair{0.0, math.Copysign(0, -1)}},
			{"NaNs", pair{nan, nan}},
			{"float32 NaNs", pair{float32(nan), float32(nan)}},
			{"maps", pair{map[string]any{"a": 1}, map[string]any{"a": 1}}},
			{"named maps", pair{namedMap{"a": 1}, namedMap{"a": 1}}},
			{"nil and empty maps", pair{map[string]any(nil), map[string]any{}}},
			{"nested NaNs", pair{map[string]any{"a": []any{nan}}, map[string]any{"a": []any{nan}}}},
			{"slices", pair{[]any{1, "a"}, []any{1, "a"}}},
			{"nil and empty slices", pair{[]any(nil), []any{}}},
			{"string slices", pair{[]string{"a"}, []string{"a"}}},
			{"nil interfaces in a list", pair{[]any{nil}, []any{nil}}},
			{"structs", pair{point{1, 2}, point{1, 2}}},
			{"pointers", pair{&point{1, 2}, &point{1, 2}}},
			{"maps of distinct types", pair{map[string]any{"a": 1}, namedMap{"a": 1}}},
			{"nil and empty named maps", pair{namedMap(nil), map[string]any{}}},
			{"slices of distinct types", pair{[]any{1}, namedSlice{1}}},
			{"NaN keys", pair{map[float64]int{nan: 1}, map[float64]int{nan: 1}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if !Equal(tc.p.A, tc.p.B) || !Equal(tc.p.B, tc.p.A) {
					t.Errorf("Equal(%#v, %#v) = false, want true", tc.p.A, tc.p.B)
				}
			})
		}
	})

	t.Run("should report different values", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			p    pair
		}{
			{"nil and a value", pair{nil, 0}},
			{"ints", pair{1, 2}},
			{"types", pair{1, int64(1)}},
			{"an int and a float", pair{1, 1.0}},
			{"floats", pair{0.5, 1.5}},
			{"a NaN and a float", pair{nan, 0.5}},
			{"map sizes", pair{map[string]any{"a": 1}, map[string]any{"a": 1, "b": 2}}},
			{"map keys", pair{map[string]any{"a": 1}, map[string]any{"b": 1}}},
			{"map values", pair{map[string]any{"a": 1}, map[string]any{"a": 2}}},
			{"map key types", pair{map[string]any{}, map[int]any{}}},
			{"map element types", pair{map[string]any{}, map[string]int{}}},
			{"slice element types", pair{[]any{}, []int{}}},
			{"NaN keys and values", pair{map[float64]int{nan: 1}, map[float64]int{nan: 2}}},
			{"slice sizes", pair{[]any{1}, []any{1, 2}}},
			{"slice items", pair{[]any{1}, []any{2}}},
			{"a nil and a value in lists", pair{[]any{nil}, []any{0}}},
			{"structs", pair{point{1, 2}, point{2, 1}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if Equal(tc.p.A, tc.p.B) || Equal(tc.p.B, tc.p.A) {
					t.Errorf("Equal(%#v, %#v) = true, want false", tc.p.A, tc.p.B)
				}
			})
		}
	})
}

func Test_Copy(t *testing.T) {
	type holder struct{ M map[string]any }

	t.Run("should return an equal value of the same type", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			v    any
		}{
			{"nil", nil},
			{"an int", 1},
			{"a string", "a"},
			{"a map of any", map[string]any{"a": []any{1, map[string]any{"b": nil}}}},
			{"a named map of any", namedMap{"a": namedMap{"b": 1}}},
			{"a slice of any", []any{1, nil, []string{"a"}}},
			{"a named slice", namedSlice{1, "a"}},
			{"a slice of strings", []string{"a", "b"}},
			{"a slice of ints", []int{1, 2}},
			{"a slice of maps", []map[string]int{{"a": 1}, nil}},
			{"a slice of errors", []error{errors.New("a"), nil}},
			{"a map of ints", map[string]int{"a": 1}},
			{"a map of int keys", map[int]any{1: []any{"a"}}},
			{"a map of slices", map[string][]int{"a": {1}, "b": nil}},
			{"a map holding a nil pointer", map[string]any{"a": (*int)(nil)}},
			{"a struct", holder{M: map[string]any{"a": 1}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got := Copy(tc.v)
				if !reflect.DeepEqual(got, tc.v) {
					t.Errorf("Copy(%#v) = %#v, want an equal value", tc.v, got)
				}
			})
		}
	})

	t.Run("should keep the nil-ness and type of the nil containers", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			v    any
		}{
			{"a nil map of any", map[string]any(nil)},
			{"a nil named map", namedMap(nil)},
			{"a nil map of ints", map[string]int(nil)},
			{"a nil slice of any", []any(nil)},
			{"a nil slice of strings", []string(nil)},
			{"a nil slice of ints", []int(nil)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got := Copy(tc.v)
				if reflect.TypeOf(got) != reflect.TypeOf(tc.v) || !reflect.ValueOf(got).IsNil() {
					t.Errorf("Copy(%#v) = %#v, want a nil value of the same type", tc.v, got)
				}
			})
		}
	})

	t.Run("should copy the maps and slices at any depth", func(t *testing.T) {
		inner := map[string]int{"k": 1}
		strs := []string{"a"}
		ints := []int{1}
		errs := []error{errors.New("a")}
		named := namedMap{"k": 1}
		v := map[string]any{"list": []any{inner, strs}, "ints": ints, "errs": errs, "named": named}

		got := Copy(v).(map[string]any)
		inner["k"], strs[0], ints[0], errs[0], named["k"] = 2, "b", 2, nil, 2

		want := map[string]any{
			"list": []any{map[string]int{"k": 1}, []string{"a"}}, "ints": []int{1}, "errs": []error{errors.New("a")},
			"named": namedMap{"k": 1},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Copy() = %#v, want %#v", got, want)
		}
	})

	t.Run("should share pointers, arrays and structs", func(t *testing.T) {
		ptr := &holder{}
		array := [1]map[string]any{{"k": 1}}
		value := holder{M: map[string]any{"k": 1}}
		got := Copy([]any{ptr, array, value}).([]any)
		array[0]["k"], value.M["k"] = 2, 2

		if got[0] != any(ptr) || got[1].([1]map[string]any)[0]["k"] != 2 || got[2].(holder).M["k"] != 2 {
			t.Errorf("Copy() = %#v, want the pointers, arrays and structs shared", got)
		}
	})
}
