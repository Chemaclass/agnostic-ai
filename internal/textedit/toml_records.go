package textedit

import (
	"fmt"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
)

func DecodeTOMLDocument(path string, data []byte) (map[string]any, error) {
	doc := map[string]any{}
	if _, err := toml.Decode(strings.TrimPrefix(string(data), "\xef\xbb\xbf"), &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return doc, nil
}
func NamedTOMLRecords(path string, records []map[string]any) (map[string]map[string]any, error) {
	out := map[string]map[string]any{}
	for _, r := range records {
		name, _ := r["name"].(string)
		if name == "" {
			return nil, fmt.Errorf("%s: native record requires a name", path)
		}
		if _, ok := out[name]; ok {
			return nil, fmt.Errorf("%s: duplicate native record %q", path, name)
		}
		out[name] = r
	}
	return out, nil
}
func NamedTOMLAnyRecords(path string, records []any) (map[string]any, error) {
	out := map[string]any{}
	for _, r := range records {
		m, ok := r.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: invalid native record in ownership state", path)
		}
		name, _ := m["name"].(string)
		if name == "" {
			return nil, fmt.Errorf("%s: native ownership record requires name", path)
		}
		out[name] = m
	}
	return out, nil
}

// TOMLTableValues decodes the tables under parent, by name.
func TOMLTableValues(path, parent string, data []byte) (map[string]any, error) {
	doc := map[string]any{}
	if _, err := toml.Decode(string(data), &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	tables, _ := doc[parent].(map[string]any)
	out := map[string]any{}
	for name, value := range tables {
		out[name] = jsonvalue.JSONRoundTrip(value)
	}
	return out, nil
}

func NativeTOMLRecords(path, key string, value any) ([]map[string]any, error) {
	if value == nil {
		return nil, nil
	}
	switch records := value.(type) {
	case []map[string]any:
		return records, nil
	case []any:
		out := make([]map[string]any, 0, len(records))
		for _, r := range records {
			m, ok := r.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s: %s must be an array of tables", path, key)
			}
			out = append(out, m)
		}
		return out, nil
	}
	return nil, fmt.Errorf("%s: %s must be an array of tables", path, key)
}
