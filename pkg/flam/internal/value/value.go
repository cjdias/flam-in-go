// Package value holds the helpers on dynamically typed values shared by the
// flam packages.
package value

import (
	"math"
	"reflect"
)

// anyMapType is the type of map[string]any, which Copy copies without
// reflection, along with the named map types based on it, such as a bag.
var anyMapType = reflect.TypeFor[map[string]any]()

// IsNil reports whether v is nil, including the case of a nil pointer,
// unsafe pointer, map, slice, function, channel or interface held by a
// non-nil interface, such as a nil *T given as an error or an any.
func IsNil(
	v any,
) bool {
	if v == nil {
		return true
	}

	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.UnsafePointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan, reflect.Interface:
		return rv.IsNil()
	}
	return false
}

// Equal reports whether a and b are equal as [reflect.DeepEqual] tells, but
// for the NaN floats, equal to each other, so that a value holding one
// equals itself, the nil and empty maps and slices, equal to each other,
// and the maps, or the slices, of distinct types sharing their key and
// element types, such as a named map type and map[string]any, compared by
// content. The maps and slices are compared element by element, at any
// depth, through the interfaces they hold, a map key being looked up by
// equality when the lookup misses it, as for a NaN key; the other values,
// structs included, are compared by reflect.DeepEqual. The values must not
// contain themselves.
func Equal(
	a any,
	b any,
) bool {
	return valueEqual(reflect.ValueOf(a), reflect.ValueOf(b))
}

// Copy returns a deep copy of v: the maps and slices, of any type, are
// copied at any depth, through the interfaces they hold, keeping their
// dynamic type and nil-ness, while the other values, pointers, arrays and
// structs included, are copied as Go assigns them, sharing the containers
// they hold. The map keys, comparable, are never copied. v must not
// contain itself.
func Copy(
	v any,
) any {
	// the common types are copied without reflection
	switch t := v.(type) {
	case map[string]any:
		return valueCopyMap(t)
	case []any:
		if t == nil {
			return t
		}
		result := make([]any, len(t))
		for i, item := range t {
			result[i] = Copy(item)
		}
		return result
	case []string:
		if t == nil {
			return t
		}
		return append(make([]string, 0, len(t)), t...)
	}

	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Map:
		if rv.IsNil() {
			return v
		}
		if rv.Type().ConvertibleTo(anyMapType) { // a named map[string]any
			copied := valueCopyMap(rv.Convert(anyMapType).Interface().(map[string]any))
			return reflect.ValueOf(copied).Convert(rv.Type()).Interface()
		}
		result := reflect.MakeMapWithSize(rv.Type(), rv.Len())
		for entry := rv.MapRange(); entry.Next(); {
			result.SetMapIndex(entry.Key(), valueCopyItem(entry.Value()))
		}
		return result.Interface()
	case reflect.Slice:
		if rv.IsNil() {
			return v
		}
		result := reflect.MakeSlice(rv.Type(), rv.Len(), rv.Len())
		if !valueHoldsContainers(rv.Type().Elem()) {
			reflect.Copy(result, rv)
			return result.Interface()
		}
		for i := range rv.Len() {
			result.Index(i).Set(valueCopyItem(rv.Index(i)))
		}
		return result.Interface()
	}
	return v
}

// valueEqual reports whether the values are equal, as described by Equal.
func valueEqual(
	a reflect.Value,
	b reflect.Value,
) bool {
	if !a.IsValid() || !b.IsValid() {
		return a.IsValid() == b.IsValid()
	}
	if a.Type() != b.Type() && !valueSameShape(a.Type(), b.Type()) {
		return false
	}

	switch a.Kind() {
	case reflect.Float32, reflect.Float64:
		x, y := a.Float(), b.Float()
		return x == y || math.IsNaN(x) && math.IsNaN(y)
	case reflect.Interface:
		return valueEqual(a.Elem(), b.Elem())
	case reflect.Map:
		if a.Len() != b.Len() {
			return false
		}
		for entry := a.MapRange(); entry.Next(); {
			other := valueMapIndex(b, entry.Key())
			if !other.IsValid() || !valueEqual(entry.Value(), other) {
				return false
			}
		}
		return true
	case reflect.Slice:
		if a.Len() != b.Len() {
			return false
		}
		for i := range a.Len() {
			if !valueEqual(a.Index(i), b.Index(i)) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a.Interface(), b.Interface())
}

// valueSameShape reports whether the types are maps, or slices, of the same
// key and element types, compared by content.
func valueSameShape(
	a reflect.Type,
	b reflect.Type,
) bool {
	switch {
	case a.Kind() == reflect.Map && b.Kind() == reflect.Map:
		return a.Key() == b.Key() && a.Elem() == b.Elem()
	case a.Kind() == reflect.Slice && b.Kind() == reflect.Slice:
		return a.Elem() == b.Elem()
	}
	return false
}

// valueMapIndex returns the value of the map m at the key, looked up by
// equality when the map lookup misses it, as for a NaN key, which no
// lookup finds, or the invalid value when there is none.
func valueMapIndex(
	m reflect.Value,
	key reflect.Value,
) reflect.Value {
	if v := m.MapIndex(key); v.IsValid() {
		return v
	}
	for entry := m.MapRange(); entry.Next(); {
		if valueEqual(entry.Key(), key) {
			return entry.Value()
		}
	}
	return reflect.Value{}
}

// valueCopyMap returns a deep copy of the map, as Copy copies a value,
// keeping its nil-ness.
func valueCopyMap(
	m map[string]any,
) map[string]any {
	if m == nil {
		return m
	}
	result := make(map[string]any, len(m))
	for key, item := range m {
		result[key] = Copy(item)
	}
	return result
}

// valueCopyItem returns a deep copy of an item of a map or slice, of the
// item type, as Copy copies a value, a nil interface item staying a nil
// interface.
func valueCopyItem(
	item reflect.Value,
) reflect.Value {
	if !valueHoldsContainers(item.Type()) || item.Kind() == reflect.Interface && item.IsNil() {
		return item
	}
	result := reflect.New(item.Type()).Elem()
	result.Set(reflect.ValueOf(Copy(item.Interface())))
	return result
}

// valueHoldsContainers reports whether the values of the type may be, or
// hold through an interface, a map or a slice Copy copies.
func valueHoldsContainers(
	t reflect.Type,
) bool {
	switch t.Kind() {
	case reflect.Interface, reflect.Map, reflect.Slice:
		return true
	}
	return false
}
