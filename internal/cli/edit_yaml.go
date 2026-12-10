package cli

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

func yamlMapValue(m *yaml.Node, key string) (int, *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i, m.Content[i+1]
		}
	}
	return -1, nil
}

func boolAtYAML(node *yaml.Node, parts []string) (*yaml.Node, error) {
	for _, part := range parts {
		if node.Kind != yaml.MappingNode || node.Anchor != "" {
			return nil, fmt.Errorf("%s is not a field of the file", strings.Join(parts, "."))
		}
		var err error
		node, err = textedit.OnlyValue(node, part)
		if err != nil {
			return nil, err
		}
	}
	if node.Kind != yaml.ScalarNode || node.ShortTag() != "!!bool" || node.Anchor != "" {
		return nil, fmt.Errorf("%s is not a boolean", strings.Join(parts, "."))
	}
	return node, nil
}

func setBool(data []byte, key string, value bool) ([]byte, error) {
	mapping, err := textedit.YAMLDocument(data)
	if err != nil {
		return nil, err
	}
	node, err := boolAtYAML(mapping, strings.Split(key, "."))
	if err != nil {
		return nil, err
	}
	start, end, err := textedit.YAMLScalarSpan(data, node)
	if err != nil {
		return nil, err
	}
	text := strconv.FormatBool(value)
	if node.Value == strings.ToUpper(node.Value) {
		text = strings.ToUpper(text)
	} else if len(node.Value) > 0 && unicode.IsUpper(rune(node.Value[0])) {
		text = strings.ToUpper(text[:1]) + text[1:]
	}
	out := textedit.SpliceEditYAML(data, start, end, text)
	return checkBoolEdit(data, out, key, value, false)
}

func setBoolOverride(data []byte, key string, value bool) ([]byte, error) {
	node, err := textedit.YAMLDocument(data)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(key, ".")
	for i, part := range parts {
		if node.Kind != yaml.MappingNode || node.Anchor != "" {
			return nil, fmt.Errorf("%s is not a field of the file", key)
		}
		_, next := yamlMapValue(node, part)
		if next == nil {
			var nested any = value
			for j := len(parts) - 1; j > i; j-- {
				nested = map[string]any{parts[j]: nested}
			}
			out, err := textedit.EditYAMLPair(data, node, part, nested)
			if err != nil {
				return nil, err
			}
			return checkBoolEdit(data, out, key, value, true)
		}
		node = next
	}
	return setBool(data, key, value)
}

func checkBoolEdit(before, after []byte, key string, value bool, allowNew bool) ([]byte, error) {
	var old, next map[string]any
	if err := yaml.Unmarshal(before, &old); err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(after, &next); err != nil {
		return nil, fmt.Errorf("the edit does not parse: %w", err)
	}
	if old == nil {
		old = map[string]any{}
	}
	path := strings.Split(key, ".")
	current := old
	for _, part := range path[:len(path)-1] {
		child, ok := current[part].(map[string]any)
		if !ok {
			if !allowNew {
				return nil, fmt.Errorf("%s is not a field", key)
			}
			child = map[string]any{}
			current[part] = child
		}
		current = child
	}
	current[path[len(path)-1]] = value
	if !reflect.DeepEqual(old, next) {
		return nil, errors.New("the edit changes other values")
	}
	return after, nil
}

func setBuiltin(data []byte, name string, enabled bool) ([]byte, error) {
	return setListMember(data, "builtins", name, enabled)
}

func setListMember(data []byte, key, name string, enabled bool) ([]byte, error) {
	mapping, err := textedit.YAMLDocument(data)
	if err != nil {
		return nil, err
	}
	_, list := yamlMapValue(mapping, key)
	if list == nil {
		var values map[string]any
		if err := yaml.Unmarshal(data, &values); err != nil {
			return nil, err
		}
		if _, inherited := values[key]; inherited {
			return nil, fmt.Errorf("%s is inherited from a YAML merge; write an explicit list before editing it", key)
		}
		if !enabled {
			return data, nil
		}
		out, err := textedit.EditYAMLPair(data, mapping, key, []string{name})
		if err != nil {
			return nil, err
		}
		return checkListEdit(data, out, key, []string{name})
	}
	if list.Kind != yaml.SequenceNode || list.Anchor != "" || list.Tag != "!!seq" {
		return nil, fmt.Errorf("%s is not a plain list", key)
	}
	var names []string
	for _, item := range list.Content {
		if item.Kind != yaml.ScalarNode || item.Tag != "!!str" {
			return nil, fmt.Errorf("%s contains a non-string", key)
		}
		names = append(names, item.Value)
	}
	index := slices.Index(names, name)
	if enabled == (index >= 0) {
		return data, nil
	}
	if list.Style&yaml.FlowStyle != 0 {
		return setFlowListMember(data, list, key, name, names, index, enabled)
	}
	if len(list.Content) == 0 {
		return nil, fmt.Errorf("%s: an empty block list is not editable", key)
	}
	if enabled {
		last := list.Content[len(list.Content)-1]
		start, at, err := textedit.YAMLScalarSpan(data, last)
		if err != nil {
			return nil, err
		}
		for at < len(data) && data[at] != '\n' {
			at++
		}
		if at < len(data) {
			at++
		}
		newline := "\n"
		if bytes.Contains(data, []byte("\r\n")) {
			newline = "\r\n"
		}
		lineStart := bytes.LastIndexByte(data[:start], '\n') + 1
		prefix := string(data[lineStart:start])
		if strings.TrimSpace(prefix) != "-" {
			return nil, fmt.Errorf("%s: item is not on its own line", key)
		}
		text := prefix + name + newline
		if at > 0 && data[at-1] != '\n' {
			text = newline + text
		}
		return checkListEdit(data, textedit.SpliceEditYAML(data, at, at, text), key, append(names, name))
	}
	item := list.Content[index]
	start, end, err := textedit.YAMLScalarSpan(data, item)
	if err != nil {
		return nil, err
	}
	lineStart := bytes.LastIndexByte(data[:start], '\n') + 1
	if strings.TrimSpace(string(data[lineStart:start])) != "-" {
		return nil, fmt.Errorf("%s: item is not on its own line", key)
	}
	lineEnd := end
	for lineEnd < len(data) && data[lineEnd] != '\n' {
		lineEnd++
	}
	tail := data[end:lineEnd]
	replacement := ""
	if comment := bytes.IndexByte(tail, '#'); comment >= 0 {
		newline := "\n"
		if bytes.HasSuffix(tail, []byte("\r")) {
			newline = "\r\n"
		}
		prefix := string(data[lineStart:start])
		replacement = prefix[:strings.IndexByte(prefix, '-')] + strings.TrimSuffix(string(tail[comment:]), "\r") + newline
	}
	if lineEnd < len(data) {
		lineEnd++
	}
	out := textedit.SpliceEditYAML(data, lineStart, lineEnd, replacement)
	if len(list.Content) == 1 {
		keyNode, _ := textedit.TopLevelPair(mapping, key)
		at, err := textedit.YAMLNodeOffset(out, keyNode)
		if err != nil {
			return nil, err
		}
		colon := bytes.IndexByte(out[at:], ':')
		if colon < 0 {
			return nil, fmt.Errorf("%s: missing colon", key)
		}
		at += colon + 1
		out = textedit.SpliceEditYAML(out, at, at, " []")
	}
	return checkListEdit(data, out, key, slices.Delete(names, index, index+1))
}

// setFlowListMember adds name to, or removes the item at index from, a
// `[a, b]` list, along with the comma that separated it.
func setFlowListMember(data []byte, list *yaml.Node, key, name string, names []string, index int, enabled bool) ([]byte, error) {
	end, err := textedit.YAMLCollectionEnd(data, list)
	if err != nil {
		return nil, err
	}
	if enabled {
		at := end - 1
		text := name
		if len(list.Content) > 0 {
			_, at, err = textedit.YAMLScalarSpan(data, list.Content[len(list.Content)-1])
			text = ", " + name
		}
		if err != nil {
			return nil, err
		}
		out := textedit.SpliceEditYAML(data, at, at, text)
		return checkListEdit(data, out, key, append(names, name))
	}
	start, finish, err := textedit.YAMLScalarSpan(data, list.Content[index])
	if err != nil {
		return nil, err
	}
	comma := -1
	left, right := finish, end-1
	if index > 0 {
		_, left, err = textedit.YAMLScalarSpan(data, list.Content[index-1])
		right = start
	} else if len(list.Content) > 1 {
		right, _, err = textedit.YAMLScalarSpan(data, list.Content[1])
	}
	if err != nil {
		return nil, err
	}
	if found := textedit.YAMLEditComma(data[left:right]); found >= 0 {
		comma = left + found
	}
	if len(list.Content) > 1 && comma < 0 {
		return nil, fmt.Errorf("%s: missing item separator", key)
	}
	if comma >= 0 && !bytes.ContainsAny(data[left:right], "#\r\n") {
		if index > 0 {
			start = left
		} else {
			finish = right
		}
		comma = -1
	}
	var out []byte
	if comma >= finish {
		out = textedit.SpliceEditYAML(data, comma, comma+1, "")
		out = textedit.SpliceEditYAML(out, start, finish, "")
	} else {
		out = textedit.SpliceEditYAML(data, start, finish, "")
		if comma >= 0 {
			out = textedit.SpliceEditYAML(out, comma, comma+1, "")
		}
	}
	return checkListEdit(data, out, key, slices.Delete(names, index, index+1))
}

func checkListEdit(before, after []byte, key string, names []string) ([]byte, error) {
	var old, next map[string]any
	if err := yaml.Unmarshal(before, &old); err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(after, &next); err != nil {
		return nil, fmt.Errorf("the edit does not parse: %w", err)
	}
	if old == nil {
		old = map[string]any{}
	}
	list := make([]any, len(names))
	for i, name := range names {
		list[i] = name
	}
	old[key] = list
	if !reflect.DeepEqual(old, next) {
		return nil, errors.New("the edit changes other values")
	}
	return after, nil
}
