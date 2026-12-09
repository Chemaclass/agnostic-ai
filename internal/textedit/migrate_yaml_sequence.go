package textedit

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// YAMLSequenceRewrite renames the top-level key Key to NewKey, whose
// value is a list, and replaces the items Items holds by index, each in
// the quote style it had.
type YAMLSequenceRewrite struct {
	Key, NewKey string
	Items       map[int]string
}

// RewriteTopLevelYAMLSequence applies rw to the YAML document src at the
// positions yaml.v3 reports, so comments, key order, quoting, flow or
// block style, and every other byte stay as written. It fails, writing
// nothing, on a list item that is not a one-line scalar, and when the
// result would not decode to the same document apart from the rewrite.
func RewriteTopLevelYAMLSequence(src string, rw YAMLSequenceRewrite) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		return "", err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode || doc.Content[0].Style&yaml.FlowStyle != 0 {
		return "", errors.New("not a block mapping")
	}
	mapping := doc.Content[0]
	key, value := TopLevelPair(mapping, rw.Key)
	if key == nil {
		return "", fmt.Errorf("no top-level key %q", rw.Key)
	}
	if newKey, _ := TopLevelPair(mapping, rw.NewKey); newKey != nil && rw.NewKey != rw.Key {
		return "", fmt.Errorf("%s: is already set", rw.NewKey)
	}
	if key.Style != 0 || value.Kind != yaml.SequenceNode || value.Anchor != "" || value.Tag != "!!seq" {
		return "", fmt.Errorf("%s: is not a plain key with a list value", rw.Key)
	}
	lines := strings.SplitAfter(src, "\n")
	keyStart := key.Column - 1
	keyEnd := keyStart + len([]rune(key.Value))
	if line := []rune(lines[key.Line-1]); keyEnd > len(line) || string(line[keyStart:keyEnd]) != key.Value {
		return "", fmt.Errorf("%s: is not where the parser put it", rw.Key)
	}
	type edit struct {
		line, start, end int
		text             string
	}
	edits := []edit{{key.Line, keyStart, keyEnd, rw.NewKey}}
	for i, item := range value.Content {
		next, rewrite := rw.Items[i]
		if !rewrite {
			continue
		}
		if item.Kind != yaml.ScalarNode || item.Anchor != "" || item.Style&(yaml.LiteralStyle|yaml.FoldedStyle|yaml.TaggedStyle) != 0 {
			return "", fmt.Errorf("%s: item %d is not a one-line value", rw.Key, i+1)
		}
		end, ok := ScalarEnd([]rune(lines[item.Line-1]), item.Column-1, item)
		if !ok {
			return "", fmt.Errorf("%s: item %d is not a one-line value", rw.Key, i+1)
		}
		edits = append(edits, edit{item.Line, item.Column - 1, end, QuoteLike(item.Style, next)})
	}
	// Right to left, so an edit never moves the columns of the next one.
	slices.SortFunc(edits, func(a, b edit) int {
		if a.line != b.line {
			return b.line - a.line
		}
		return b.start - a.start
	})
	for _, e := range edits {
		line := []rune(lines[e.line-1])
		lines[e.line-1] = string(line[:e.start]) + e.text + string(line[e.end:])
	}
	out := strings.Join(lines, "")
	if err := sameSequenceApartFrom(src, out, rw); err != nil {
		return "", err
	}
	return out, nil
}

// sameSequenceApartFrom checks that after decodes to before with only
// rw applied.
func sameSequenceApartFrom(before, after string, rw YAMLSequenceRewrite) error {
	var old, next map[string]any
	if err := yaml.Unmarshal([]byte(before), &old); err != nil {
		return err
	}
	if err := yaml.Unmarshal([]byte(after), &next); err != nil {
		return fmt.Errorf("the rewrite does not parse: %w", err)
	}
	want, _ := old[rw.Key].([]any)
	want = slices.Clone(want)
	for i, v := range rw.Items {
		if i < len(want) {
			want[i] = v
		}
	}
	if !reflect.DeepEqual(next[rw.NewKey], want) {
		return fmt.Errorf("the rewrite reads %s: as %v, not %v", rw.NewKey, next[rw.NewKey], want)
	}
	delete(old, rw.Key)
	delete(next, rw.NewKey)
	if !reflect.DeepEqual(old, next) {
		return errors.New("the rewrite changes other keys")
	}
	return nil
}

// RewriteFrontmatter applies rewrite to the YAML frontmatter of the
// Markdown document src, found the way the spec loader finds it, and
// keeps the delimiters and the body byte for byte.
func RewriteFrontmatter(src string, rewrite func(string) (string, error)) (string, error) {
	const delim = "---"
	// The loader reads a file saved with Windows line endings too.
	open := delim + "\n"
	if strings.HasPrefix(src, delim+"\r\n") {
		open = delim + "\r\n"
	}
	rest, ok := strings.CutPrefix(src, open)
	if !ok {
		return "", errors.New("no frontmatter")
	}
	end := strings.Index("\n"+rest, "\n"+delim)
	if end < 0 {
		return "", errors.New("no frontmatter")
	}
	front, err := rewrite(rest[:end])
	if err != nil {
		return "", err
	}
	return open + front + rest[end:], nil
}

// RewriteYAMLSequenceItems replaces the items of the list at path, a
// chain of block mapping keys from the top, that items holds by index,
// each in the quote style it had, and leaves every other byte as
// written. It fails, writing nothing, when the result would not decode
// to the same document apart from those items.
func RewriteYAMLSequenceItems(src string, path []string, items map[int]string) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		return "", err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return "", errors.New("not a block mapping")
	}
	node := doc.Content[0]
	for _, key := range path {
		if node.Kind != yaml.MappingNode || node.Style&yaml.FlowStyle != 0 || node.Anchor != "" {
			return "", fmt.Errorf("%s: is not in a block mapping", strings.Join(path, "."))
		}
		_, value := TopLevelPair(node, key)
		if value == nil {
			return "", fmt.Errorf("no key %q", strings.Join(path, "."))
		}
		node = value
	}
	if node.Kind != yaml.SequenceNode || node.Anchor != "" || node.Tag != "!!seq" {
		return "", fmt.Errorf("%s: is not a list", strings.Join(path, "."))
	}
	lines := strings.SplitAfter(src, "\n")
	type edit struct {
		line, start, end int
		text             string
	}
	var edits []edit
	for i, item := range node.Content {
		next, rewrite := items[i]
		if !rewrite {
			continue
		}
		if item.Kind != yaml.ScalarNode || item.Anchor != "" || item.Style&(yaml.LiteralStyle|yaml.FoldedStyle|yaml.TaggedStyle) != 0 {
			return "", fmt.Errorf("%s: item %d is not a one-line value", strings.Join(path, "."), i+1)
		}
		end, ok := ScalarEnd([]rune(lines[item.Line-1]), item.Column-1, item)
		if !ok {
			return "", fmt.Errorf("%s: item %d is not a one-line value", strings.Join(path, "."), i+1)
		}
		edits = append(edits, edit{item.Line, item.Column - 1, end, QuoteLike(item.Style, next)})
	}
	slices.SortFunc(edits, func(a, b edit) int {
		if a.line != b.line {
			return b.line - a.line
		}
		return b.start - a.start
	})
	for _, e := range edits {
		line := []rune(lines[e.line-1])
		lines[e.line-1] = string(line[:e.start]) + e.text + string(line[e.end:])
	}
	out := strings.Join(lines, "")
	var before, after any
	if err := yaml.Unmarshal([]byte(src), &before); err != nil {
		return "", err
	}
	if err := yaml.Unmarshal([]byte(out), &after); err != nil {
		return "", fmt.Errorf("the rewrite does not parse: %w", err)
	}
	want, err := withSequenceItems(before, path, items)
	if err != nil {
		return "", err
	}
	if !reflect.DeepEqual(after, want) {
		return "", fmt.Errorf("the rewrite changes more than %s", strings.Join(path, "."))
	}
	return out, nil
}

// withSequenceItems returns doc with the items of the list at path
// replaced, without changing doc.
func withSequenceItems(doc any, path []string, items map[int]string) (any, error) {
	if len(path) == 0 {
		list, ok := doc.([]any)
		if !ok {
			return nil, errors.New("not a list")
		}
		list = slices.Clone(list)
		for i, v := range items {
			if i < len(list) {
				list[i] = v
			}
		}
		return list, nil
	}
	m, ok := doc.(map[string]any)
	if !ok {
		return nil, errors.New("not a mapping")
	}
	inner, err := withSequenceItems(m[path[0]], path[1:], items)
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(m))
	maps.Copy(out, m)
	out[path[0]] = inner
	return out, nil
}
