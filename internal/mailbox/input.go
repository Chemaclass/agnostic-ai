package mailbox

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

// JSON escaping can grow a message well past the limit on its text.
const MaxRequestBytes = 64 << 10

type Field struct {
	Key string
	Raw json.RawMessage
}

// Keep fields in input order so duplicate keys cannot disappear into a map.
func Fields(raw json.RawMessage) []Field {
	dec := json.NewDecoder(bytes.NewReader(raw))
	token, err := dec.Token()
	if err != nil || token != json.Delim('{') {
		return nil
	}
	fields := []Field{}
	for dec.More() {
		token, err := dec.Token()
		key, isString := token.(string)
		if err != nil || !isString {
			return nil
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil
		}
		fields = append(fields, Field{Key: key, Raw: value})
	}
	if _, err := dec.Token(); err != nil {
		return nil
	}
	return fields
}

func KeysAllowed(fields []Field, allowed ...string) bool {
	if fields == nil {
		return false
	}
	seen := make(map[string]bool, len(fields))
	for _, field := range fields {
		if seen[field.Key] || !slices.Contains(allowed, field.Key) {
			return false
		}
		seen[field.Key] = true
	}
	return true
}

func HasKind(fields []Field, kind string) bool {
	return slices.ContainsFunc(fields, func(field Field) bool {
		var value string
		return strings.EqualFold(field.Key, "type") && json.Unmarshal(field.Raw, &value) == nil && value == kind
	})
}

func MalformedGives(fields []Field) bool {
	for _, field := range fields {
		if field.Key == "gives" {
			if nested := Fields(field.Raw); nested != nil && !KeysAllowed(nested, "worktree", "paths") {
				return true
			}
		}
	}
	return false
}
