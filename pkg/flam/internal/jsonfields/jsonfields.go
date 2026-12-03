// Package jsonfields holds the parsing of the fields of the JSON objects
// of the secrets, shared by the flam secret stores.
package jsonfields

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// Parse returns the fields of the JSON object of the value, as Strings
// does, and whether the value is a JSON object, followed by spaces only.
// The error of the decoding is not returned, as it may quote the value.
func Parse(
	value string,
) (map[string]string, bool) {
	decoder := json.NewDecoder(strings.NewReader(value))
	decoder.UseNumber()
	var object map[string]any
	if err := decoder.Decode(&object); err != nil || object == nil || trailing(decoder) {
		return nil, false
	}
	return Strings(object), true
}

// Strings returns the fields of the decoded JSON object, a string field as
// is and any other JSON value as its JSON text.
func Strings(
	object map[string]any,
) map[string]string {
	fields := make(map[string]string, len(object))
	for field, item := range object {
		fields[field] = text(item)
	}
	return fields
}

// trailing reports whether the decoder holds more than spaces after the
// decoded document.
func trailing(
	decoder *json.Decoder,
) bool {
	_, err := decoder.Token()
	return !errors.Is(err, io.EOF)
}

// text returns a decoded JSON string as is, and any other decoded JSON
// value as its JSON text.
func text(
	value any,
) string {
	if s, ok := value.(string); ok {
		return s
	}
	// a value decoded from JSON always encodes
	data, _ := json.Marshal(value)
	return string(data)
}
