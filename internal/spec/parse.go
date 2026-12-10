package spec

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// ParseMarkdownBytes parses an in-memory spec document and returns the
// resulting Entry. Used by callers that have a spec body in hand and
// no on-disk path (e.g. the WASM playground) — Path is left empty so
// adapters that emit per-file outputs fall back to the entry's Name.
//
// The data must be UTF-8 with optional `---` frontmatter on top.
func ParseMarkdownBytes(kind Kind, data []byte) (Entry, error) {
	front, body, err := splitFrontmatter(data)
	if err != nil {
		return Entry{}, err
	}
	name, _ := front.meta["name"].(string)
	return Entry{
		Kind:                kind,
		Name:                name,
		Meta:                front.meta,
		MetaKeys:            front.keys,
		NestedKeys:          front.nestedKeys,
		MetaStyles:          front.styles,
		DuplicateKeys:       front.duplicates,
		Body:                body,
		OpeningBlockKept:    front.bodyOnly,
		UnclosedFrontmatter: front.unclosed,
	}, nil
}

// ParseYAMLBytes parses an in-memory YAML spec (hook, MCP, settings, or
// environment; no frontmatter) and returns the Entry.
func ParseYAMLBytes(kind Kind, data []byte) (Entry, error) {
	e, err := decodeYAMLEntry(data)
	if err != nil {
		return Entry{}, errs.YAMLLine(err, data)
	}
	e.Kind = kind
	return e, nil
}

func parseMarkdown(path string) (Entry, error) {
	return parseMarkdownWithAccess(path, projectfs.Access{})
}

func parseMarkdownWithAccess(path string, files projectfs.Access) (Entry, error) {
	data, err := readFile(path, files)
	if err != nil {
		return Entry{}, fmt.Errorf("read: %w", err)
	}
	parts := scanFrontmatter(data)
	front, body, err := parts.decode()
	if err != nil {
		lineOffset := bytes.Count(data[:len(data)-len(parts.source)], []byte("\n"))
		return Entry{}, formatYAMLError(path, err, lineOffset, normalizeLineEndings(parts.yaml))
	}
	name, _ := front.meta["name"].(string)
	return Entry{
		Path:                path,
		Name:                name,
		Meta:                front.meta,
		MetaKeys:            front.keys,
		NestedKeys:          front.nestedKeys,
		MetaStyles:          front.styles,
		DuplicateKeys:       front.duplicates,
		Body:                string(normalizeLineEndings(body)),
		OpeningBlockKept:    front.bodyOnly,
		UnclosedFrontmatter: front.unclosed,
		BodyLine:            bytes.Count(data[:len(data)-len(body)], []byte("\n")) + 1,
	}, nil
}

func parseYAML(path string) (Entry, error) {
	return parseYAMLWithAccess(path, projectfs.Access{})
}

func parseYAMLWithAccess(path string, files projectfs.Access) (Entry, error) {
	data, err := readFile(path, files)
	if err != nil {
		return Entry{}, fmt.Errorf("read: %w", err)
	}
	return parseYAMLData(path, data)
}

func parseYAMLData(path string, data []byte) (Entry, error) {
	e, err := decodeYAMLEntry(data)
	if err != nil {
		return Entry{}, formatYAMLError(path, err, 0, data)
	}
	e.Path = path
	return e, nil
}

// decodeYAMLEntry parses a pure YAML spec into an Entry without Kind or
// Path.
func decodeYAMLEntry(data []byte) (Entry, error) {
	var node yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&node); err != nil && !errors.Is(err, io.EOF) {
		return Entry{}, err
	}
	if len(node.Content) > 0 {
		if root := node.Content[0]; root.Kind != yaml.MappingNode && !emptyYAMLNode(root) {
			return Entry{}, errors.New("a spec file holds a mapping of fields (key: value) at the top level")
		}
	}
	// yaml.Unmarshal reads the first document only, so a spec after a
	// `---` line would be dropped without a word.
	for {
		var next yaml.Node
		err := decoder.Decode(&next)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Entry{}, err
		}
		if len(next.Content) > 0 && !emptyYAMLNode(next.Content[0]) {
			return Entry{}, errors.New("a spec file holds one spec, and this one holds more than one YAML document; move each spec after a `---` line to its own file")
		}
	}
	front, err := nodeToOrderedMap(&node)
	if err != nil {
		return Entry{}, err
	}
	if front.meta == nil {
		front.meta = map[string]any{}
	}
	name, _ := front.meta["name"].(string)
	return Entry{
		Name:          name,
		Meta:          front.meta,
		MetaKeys:      front.keys,
		NestedKeys:    nestedKeyOrders(&node, front.meta),
		MetaStyles:    front.styles,
		DuplicateKeys: front.duplicates,
		Literals:      literalTags(&node),
	}, nil
}

// emptyYAMLNode reports a document that holds nothing: null or a bare `~`.
func emptyYAMLNode(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.Tag == "!!null"
}

// literalArguments returns v, the decoded value of key, with the
// unquoted numbers and booleans of an `args` list replaced by their
// text as written. A program reads its arguments as text, so
// `--port, 8080` means "8080" and `0755` is no 493. It looks inside
// nested mappings, so `x-<target>.args` is read the same way. An `env`
// value is text to the program too, and literalTags marks such a value
// as a plain setting, since a number or boolean is no secret.
func literalArguments(key string, node *yaml.Node, v any) any {
	if node.Kind == yaml.AliasNode && node.Alias != nil {
		node = node.Alias
	}
	switch value := v.(type) {
	case []any:
		if node.Kind != yaml.SequenceNode || len(node.Content) != len(value) {
			return v
		}
		switch key {
		case "args":
			for i, item := range node.Content {
				if plainNumberOrBool(item) {
					value[i] = item.Value
				}
			}
		case MCPCommandCandidatesField:
			for i, item := range node.Content {
				value[i] = literalArguments("", item, value[i])
			}
		}
	case map[string]any:
		if node.Kind != yaml.MappingNode {
			return v
		}
		for i := 0; i+1 < len(node.Content); i += 2 {
			name, item := node.Content[i].Value, node.Content[i+1]
			decoded, ok := value[name]
			if !ok {
				continue
			}
			if key == "env" && plainNumberOrBool(item) {
				value[name] = resolveAlias(item).Value
				continue
			}
			value[name] = literalArguments(name, item, decoded)
		}
	}
	return v
}

// plainNumberOrBool reports whether n is a number or boolean written
// without quotes or a tag of its own.
func plainNumberOrBool(n *yaml.Node) bool {
	n = resolveAlias(n)
	if n.Kind != yaml.ScalarNode || n.Style != 0 {
		return false
	}
	switch n.ShortTag() {
	case "!!int", "!!float", "!!bool":
		return true
	}
	return false
}

// decodedMapping is a YAML mapping read for a spec: its values, the
// order of its keys, how the author quoted scalar values, and the keys
// written more than once.
type decodedMapping struct {
	meta     map[string]any
	bodyOnly bool
	// unclosed is set when the text opens with a line that is `---`
	// alone and the split found no closing delimiter.
	unclosed   bool
	keys       []string
	nestedKeys map[string][]string
	styles     map[string]yaml.Style
	// duplicates lists each key a second occurrence repeats, in the order
	// the repeat first appears. The last value wins in meta.
	duplicates []string
}

// decodeYAMLOrdered parses a YAML document into a map, an ordered key
// slice, and per-key value styles so adapters can re-emit the
// frontmatter in source order with the author's original scalar style
// (plain vs. double-quoted, etc.). Empty input returns empty map and
// nil keys/styles.
func decodeYAMLOrdered(data []byte) (decodedMapping, error) {
	var node yaml.Node
	if err := yaml.Unmarshal(data, &node); err != nil {
		return decodedMapping{}, err
	}
	if len(node.Content) > 0 {
		value := node.Content[0]
		if value.Kind != yaml.MappingNode && (value.Tag != "!!null" || value.Value != "") {
			return decodedMapping{bodyOnly: true}, nil
		}
	}
	front, err := nodeToOrderedMap(&node)
	if err != nil {
		return decodedMapping{}, err
	}
	if front.meta == nil {
		front.meta = map[string]any{}
	}
	front.nestedKeys = nestedKeyOrders(&node, front.meta)
	return front, nil
}

// nodeToOrderedMap converts a YAML mapping node to its values, ordered
// keys, per-key value styles, and repeated keys. Non-mapping inputs
// return the zero value; the DocumentNode wrapper is peeled when
// present. A value that fails to decode, such as a nested repeated key,
// returns its error; only the capability restrictions are kept as nodes
// for validation to report. The styles map only carries entries
// for scalar values whose Style was non-default; missing keys mean "let
// the encoder choose" at re-emit time.
func nodeToOrderedMap(n *yaml.Node) (decodedMapping, error) {
	if n == nil {
		return decodedMapping{}, nil
	}
	if n.Kind == yaml.DocumentNode {
		if len(n.Content) == 0 {
			return decodedMapping{}, nil
		}
		return nodeToOrderedMap(n.Content[0])
	}
	if n.Kind != yaml.MappingNode {
		return decodedMapping{}, nil
	}
	out := decodedMapping{
		meta: make(map[string]any, len(n.Content)/2),
		keys: make([]string, 0, len(n.Content)/2),
	}
	seen := make(map[string]bool, len(n.Content)/2)
	reported := map[string]bool{}
	content, err := MappingPairs(n)
	if err != nil {
		return decodedMapping{}, err
	}
	for i := 0; i+1 < len(content); i += 2 {
		keyNode := content[i]
		valNode := content[i+1]
		if seen[keyNode.Value] && !reported[keyNode.Value] {
			reported[keyNode.Value] = true
			out.duplicates = append(out.duplicates, keyNode.Value)
		}
		seen[keyNode.Value] = true
		v, err := decodeNodeValue(valNode)
		if err != nil {
			// Keep malformed restrictions for capability validation.
			if keyNode.Value != capabilityKey && keyNode.Value != "allowed-tools" {
				return decodedMapping{}, err
			}
			v = valNode
		}
		if _, dup := out.meta[keyNode.Value]; !dup {
			out.keys = append(out.keys, keyNode.Value)
		}
		out.meta[keyNode.Value] = literalArguments(keyNode.Value, valNode, v)
		if valNode.Kind == yaml.ScalarNode && valNode.Style != 0 {
			if out.styles == nil {
				out.styles = make(map[string]yaml.Style)
			}
			out.styles[keyNode.Value] = valNode.Style
		}
	}
	return out, nil
}

// decodeNodeValue returns what n.Decode into an interface returns. The
// YAML library checks a mapping for repeated keys by comparing every
// pair, which takes time quadratic in the mapping's size, so plain
// mappings and lists are built here in linear time. Anything the fast
// path does not cover, such as an alias, a merge key, a repeated key, or
// a tag other than the default one, goes to the library, which also
// words every error.
func decodeNodeValue(n *yaml.Node) (any, error) {
	if v, ok := decodePlainNode(n); ok {
		return v, nil
	}
	var v any
	err := n.Decode(&v)
	return v, err
}

func decodePlainNode(n *yaml.Node) (any, bool) {
	switch n.Kind {
	case yaml.ScalarNode:
		var v any
		if err := n.Decode(&v); err != nil {
			return nil, false
		}
		return v, true
	case yaml.SequenceNode:
		if n.ShortTag() != "!!seq" {
			return nil, false
		}
		list := make([]any, len(n.Content))
		for i, item := range n.Content {
			v, ok := decodePlainNode(item)
			if !ok {
				return nil, false
			}
			list[i] = v
		}
		return list, true
	case yaml.MappingNode:
		return decodePlainMapping(n)
	}
	return nil, false
}

type plainKey struct {
	kind  yaml.Kind
	value string
}

func decodePlainMapping(n *yaml.Node) (any, bool) {
	if n.ShortTag() != "!!map" || len(n.Content)%2 != 0 {
		return nil, false
	}
	pairs := len(n.Content) / 2
	seen := make(map[plainKey]struct{}, pairs)
	stringKeys := true
	for i := 0; i < len(n.Content); i += 2 {
		key := n.Content[i]
		if key.Kind != yaml.ScalarNode {
			return nil, false
		}
		tag := key.ShortTag()
		if tag == "!!merge" {
			return nil, false
		}
		if tag != "!!str" {
			stringKeys = false
		}
		id := plainKey{key.Kind, key.Value}
		if _, dup := seen[id]; dup {
			return nil, false
		}
		seen[id] = struct{}{}
	}
	if stringKeys {
		out := make(map[string]any, pairs)
		for i := 0; i < len(n.Content); i += 2 {
			v, ok := decodePlainNode(n.Content[i+1])
			if !ok {
				return nil, false
			}
			out[n.Content[i].Value] = v
		}
		return out, true
	}
	out := make(map[any]any, pairs)
	for i := 0; i < len(n.Content); i += 2 {
		k, ok := decodePlainNode(n.Content[i])
		if !ok || (k != nil && !reflect.TypeOf(k).Comparable()) {
			return nil, false
		}
		v, ok := decodePlainNode(n.Content[i+1])
		if !ok {
			return nil, false
		}
		out[k] = v
	}
	return out, true
}

// normalizeLineEndings converts CRLF to LF for parsed spec text.
func normalizeLineEndings(b []byte) []byte {
	if !bytes.Contains(b, []byte("\r\n")) {
		return b
	}
	return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
}

// MaxFileBytes is the most one spec file may hold. A spec is prose or a
// small YAML file: the largest in this repository is 9 KB, and the
// largest file a skill bundles is 80 KB. Skill assets are copied, not
// parsed, so the limit does not apply to them.
const MaxFileBytes = projectfs.MaxFileBytes

// ReadFile reads a spec file, which must be a regular file, or a link to
// one, of at most MaxFileBytes. Every spec file the loader parses is read
// here, so a pipe is refused instead of waited on, and a huge file is
// refused instead of held in memory.
func ReadFile(path string) ([]byte, error) {
	return readFile(path, projectfs.Access{})
}

func readFile(path string, files projectfs.Access) ([]byte, error) {
	return files.ReadRegularFile(path, MaxFileBytes)
}
