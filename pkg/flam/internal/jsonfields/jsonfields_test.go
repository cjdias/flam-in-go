package jsonfields

import (
	"reflect"
	"testing"
)

// The test lives next to the package, unlike the other tests of flam,
// since an internal package cannot be imported from the tests directory.

// equal fails the test when got is not deeply equal to want.
func equal(t *testing.T, name string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

func Test_Parse(t *testing.T) {
	t.Run("should return the fields of a JSON object", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			value string
			want  map[string]string
		}{
			{"empty object", ` {} `, map[string]string{}},
			{
				"fields of any type",
				`{"s": "text", "n": 5432, "f": 1.50, "b": true, "z": null, "a": [1, "x"], "o": {"k": "v"}}`,
				map[string]string{"s": "text", "n": "5432", "f": "1.50", "b": "true", "z": "null", "a": `[1,"x"]`, "o": `{"k":"v"}`},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got, ok := Parse(tc.value)
				equal(t, "ok", ok, true)
				equal(t, "Parse()", got, tc.want)
			})
		}
	})

	t.Run("should refuse a value other than a JSON object", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			value string
		}{
			{"text", "s3cret"},
			{"array", `[1]`},
			{"null", `null`},
			{"string", `"s3cret"`},
			{"trailing document", `{} {}`},
			{"trailing text", `{"a": 1} x`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got, ok := Parse(tc.value)
				equal(t, "ok", ok, false)
				equal(t, "Parse()", got, map[string]string(nil))
			})
		}
	})
}

func Test_Strings(t *testing.T) {
	t.Run("should return the text of each field", func(t *testing.T) {
		got := Strings(map[string]any{"s": "text", "n": 1.5, "b": false})
		equal(t, "Strings()", got, map[string]string{"s": "text", "n": "1.5", "b": "false"})
	})
}
