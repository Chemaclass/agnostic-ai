package emit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
)

// MarshalJSONIndent renders v as indented JSON without HTML escaping
// using a 2-space indent. Equivalent to MarshalJSONIndentWith(v, "  ").
//
// Go's default json.MarshalIndent escapes `&`, `<`, `>` as `&`,
// `<`, `>` for browser safety. That mangles shell commands
// in settings files (e.g. `cmd1 && cmd2` becomes `cmd1 && cmd2`),
// which the user must then read in escaped form. Adapters write files
// consumed by CLIs, not browsers, so HTML escaping is off by default.
func MarshalJSONIndent(v any) ([]byte, error) {
	return MarshalJSONIndentWith(v, "  ")
}

// MarshalJSONIndentWith renders v as indented JSON without HTML escaping
// using the given indent string (typically "  ", "    ", or "\t"). Used
// by adapters that want to preserve the indent style of a hand-authored
// file across a sync round-trip.
func MarshalJSONIndentWith(v any, indent string) ([]byte, error) {
	if indent == "" {
		indent = "  "
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", indent)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	out := buf.Bytes()
	if n := len(out); n > 0 && out[n-1] == '\n' {
		out = out[:n-1]
	}
	if doc, ok := v.(*OrderedJSON); ok && doc.leadingBOM {
		out = append([]byte("\xef\xbb\xbf"), out...)
	}
	return out, nil
}

// DetectJSONIndent scans data for the first nested line and returns its
// leading whitespace. Returns "" when the file is single-line or empty,
// letting the caller fall back to a default.
func DetectJSONIndent(data []byte) string {
	// Skip first line (the opening `{` or `[`).
	for i := range data {
		if data[i] != '\n' {
			continue
		}
		// Found the end of the first line. Read indent of next non-empty
		// line up to the first non-whitespace rune.
		j := i + 1
		for j < len(data) && (data[j] == '\n' || data[j] == '\r') {
			j++
		}
		start := j
		for j < len(data) && (data[j] == ' ' || data[j] == '\t') {
			j++
		}
		if j > start && j < len(data) {
			return string(data[start:j])
		}
		return ""
	}
	return ""
}

// OrderedJSON is a JSON object that preserves insertion order on
// round-trip. Adapters use it for files the user hand-edits
// (`.claude/settings.json`, opencode's `mcp` block, etc.) so the
// author's key sequence survives a `sync` instead of being
// alpha-sorted by `encoding/json`'s default map iteration.
//
// Nested objects parsed from disk land in `vals` as `json.RawMessage`
// so their inner key order is preserved byte-for-byte. New values
// added via Set are re-marshaled and so follow Go map iteration
// order (alpha-sorted by `encoding/json`), but the top-level key the
// user authored stays where they put it.
type OrderedJSON struct {
	leadingBOM bool
	keys       []string
	vals       map[string]json.RawMessage
}

// NewOrderedJSON returns an empty OrderedJSON ready for Set / Get.
func NewOrderedJSON() *OrderedJSON {
	return &OrderedJSON{vals: map[string]json.RawMessage{}}
}

// Len reports the number of keys.
func (o *OrderedJSON) Len() int {
	if o == nil {
		return 0
	}
	return len(o.keys)
}

// Keys returns the keys in insertion order. Mutating the returned
// slice does not affect the OrderedJSON.
func (o *OrderedJSON) Keys() []string {
	if o == nil {
		return nil
	}
	out := make([]string, len(o.keys))
	copy(out, o.keys)
	return out
}

// Get returns the raw JSON for key and whether it was present.
func (o *OrderedJSON) Get(key string) (json.RawMessage, bool) {
	if o == nil {
		return nil, false
	}
	v, ok := o.vals[key]
	return v, ok
}

// Set assigns val for key, marshaling val to JSON. New keys append
// at the end; existing keys retain their position.
func (o *OrderedJSON) Set(key string, val any) error {
	raw, err := MarshalJSONIndent(val)
	if err != nil {
		return err
	}
	o.setRaw(key, raw)
	return nil
}

// SetAt assigns val for key like Set, but a new key lands at index i,
// clamped to the current keys, instead of at the end.
func (o *OrderedJSON) SetAt(i int, key string, val any) error {
	raw, err := MarshalJSONIndent(val)
	if err != nil {
		return err
	}
	o.setRawAt(i, key, raw)
	return nil
}

// SetRaw assigns a pre-marshaled json.RawMessage for key. Useful when
// the caller wants to carry over a value byte-for-byte from another
// OrderedJSON.
func (o *OrderedJSON) SetRaw(key string, raw json.RawMessage) {
	o.setRaw(key, append(json.RawMessage(nil), raw...))
}

func (o *OrderedJSON) setRaw(key string, raw json.RawMessage) {
	o.setRawAt(len(o.keys), key, raw)
}

func (o *OrderedJSON) setRawAt(i int, key string, raw json.RawMessage) {
	if o.vals == nil {
		o.vals = map[string]json.RawMessage{}
	}
	if _, ok := o.vals[key]; !ok {
		o.keys = slices.Insert(o.keys, max(0, min(i, len(o.keys))), key)
	}
	o.vals[key] = raw
}

// Delete removes key. No-op when key is absent.
func (o *OrderedJSON) Delete(key string) {
	if o == nil {
		return
	}
	if _, ok := o.vals[key]; !ok {
		return
	}
	delete(o.vals, key)
	for i, k := range o.keys {
		if k == key {
			o.keys = append(o.keys[:i], o.keys[i+1:]...)
			break
		}
	}
}

// UnmarshalJSON parses data as a JSON object and records keys in
// source order. Values are kept as RawMessage so nested key order
// inside untouched subtrees survives byte-for-byte.
func (o *OrderedJSON) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if tok == nil {
		o.keys = nil
		o.vals = map[string]json.RawMessage{}
		return nil
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return fmt.Errorf("OrderedJSON: expected object, got %v", tok)
	}
	o.keys = o.keys[:0]
	o.vals = map[string]json.RawMessage{}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return err
		}
		key, ok := keyTok.(string)
		if !ok {
			return errors.New("OrderedJSON: non-string key")
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return err
		}
		if _, dup := o.vals[key]; !dup {
			o.keys = append(o.keys, key)
		}
		o.vals[key] = raw
	}
	if _, err := dec.Token(); err != nil && err != io.EOF {
		return err
	}
	return nil
}

// MarshalJSON renders the object in insertion order with two-space
// indent, matching MarshalJSONIndent's style. Empty objects render
// as `{}`.
func (o OrderedJSON) MarshalJSON() ([]byte, error) {
	if len(o.keys) == 0 {
		return []byte("{}"), nil
	}
	var buf bytes.Buffer
	buf.WriteString("{\n")
	for i, k := range o.keys {
		if i > 0 {
			buf.WriteString(",\n")
		}
		keyBytes, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		buf.WriteString("  ")
		buf.Write(keyBytes)
		buf.WriteString(": ")
		indentRawJSON(&buf, o.vals[k], "  ")
	}
	buf.WriteString("\n}")
	return buf.Bytes(), nil
}

// indentRawJSON rewrites compact RawMessage bytes (which `encoding/json`
// produces when reading a value via Decode) into the same two-space
// indented form MarshalJSONIndent emits, prepending `prefix` to every
// line after the first so the nested value lines up with its parent.
func indentRawJSON(buf *bytes.Buffer, raw json.RawMessage, prefix string) {
	var tmp bytes.Buffer
	if err := json.Indent(&tmp, raw, prefix, "  "); err != nil {
		// Fall back to the original bytes; never panic on an emit path.
		buf.Write(raw)
		return
	}
	buf.Write(tmp.Bytes())
}

// MarshalJSONCompact renders v as compact JSON without HTML escaping, so
// a value read back and written again keeps its `<`, `>`, and `&`.
func MarshalJSONCompact(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// MarshalOrderedObject renders values as a JSON object whose keys follow
// order, since Go alphabetizes map keys. marshal renders each value.
func MarshalOrderedObject[V any](order []string, values map[string]V, marshal func(any) ([]byte, error)) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, name := range order {
		if i > 0 {
			buf.WriteByte(',')
		}
		key, err := json.Marshal(name)
		if err != nil {
			return nil, err
		}
		val, err := marshal(values[name])
		if err != nil {
			return nil, err
		}
		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(val)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}
