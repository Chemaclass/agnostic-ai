package jsonvalue

import (
	"maps"
	"slices"
	"strconv"
)

// StringSlice coerces a YAML-unmarshaled `any` value into a
// []string, dropping non-string elements. Returns nil for missing or
// non-list values.
func StringSlice(v any) []string {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// WalkStrings calls visit with each string in value, its path such
// as `x-claude.env.TOKEN` or `requestOptions.proxy`, and the map key it
// sits under.
func WalkStrings(path, key string, value any, visit func(path, key, value string)) {
	switch v := value.(type) {
	case string:
		visit(path, key, v)
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(v)) {
			WalkStrings(path+"."+k, k, v[k], visit)
		}
	case []any:
		for i, item := range v {
			WalkStrings(path+"["+strconv.Itoa(i)+"]", key, item, visit)
		}
	case []string:
		for i, item := range v {
			WalkStrings(path+"["+strconv.Itoa(i)+"]", key, item, visit)
		}
	}
}
