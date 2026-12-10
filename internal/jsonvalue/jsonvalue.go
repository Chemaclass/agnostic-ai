// Package jsonvalue reads and compares decoded setting values the way JSON
// reads them, so a number decoded from YAML, TOML or JSON compares equal.
package jsonvalue

import (
	"encoding/json"
	"reflect"
)

// JSONRoundTrip returns v as JSON decodes it, so a spec integer compares
// equal to the number read back from a native file.
func JSONRoundTrip(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if json.Unmarshal(raw, &out) != nil {
		return v
	}
	return out
}

// SameSetting compares two values as JSON sees them, so a TOML int64,
// a YAML int, and a recorded float64 of one number are equal.
func SameSetting(a, b any) bool {
	return reflect.DeepEqual(JSONRoundTrip(a), JSONRoundTrip(b))
}

// EqualScalar compares two scalar `any` values without bringing in
// reflect.DeepEqual for the hot import path. Handles the string / bool
// / numeric shapes the codex merger walks.
func EqualScalar(a, b any) bool {
	switch av := a.(type) {
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	case bool:
		bv, ok := b.(bool)
		return ok && av == bv
	case int:
		bv, ok := b.(int)
		return ok && av == bv
	case int64:
		bv, ok := b.(int64)
		return ok && av == bv
	case float64:
		bv, ok := b.(float64)
		return ok && av == bv
	}
	return false
}

// SameScalar is EqualScalar that also matches two absent values.
func SameScalar(a, b any) bool {
	return a == nil && b == nil || EqualScalar(a, b)
}
