package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// nativeAgentMarkdown exposes frontmatter after a BOM or blank lines, as the
// spec loader does, before an agent importer edits individual fields.
func nativeAgentMarkdown(data []byte) []byte {
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	data = bytes.TrimPrefix(data, []byte("\U0000FEFF"))
	if lead := bytes.TrimLeft(data, "\r\n"); bytes.HasPrefix(lead, []byte("---")) {
		data = lead
	}
	return data
}

// agentImportFrontmatter resolves merge keys and aliased values before
// import moves fields. Removing an anchor then leaves its other uses valid.
func agentImportFrontmatter(data []byte) (*yaml.Node, string, error) {
	mapping, rest, ok := textedit.FrontmatterNode(nativeAgentMarkdown(data))
	if !ok {
		return nil, "", nil
	}
	// Validate the whole document before expanding any alias. The decoder
	// can then enforce its cycle and expansion limits on the original graph.
	var checked map[string]any
	if err := mapping.Decode(&checked); err != nil {
		return nil, "", err
	}
	resolved, err := copyAgentValue(mapping)
	return resolved, rest, err
}

// copyAgentValue preserves mapping order, scalar styles, and sequence order.
// Its caller first checks the value with the YAML decoder's alias limits.
func copyAgentValue(node *yaml.Node) (*yaml.Node, error) {
	if node.Kind == yaml.AliasNode {
		out, err := copyAgentValue(node.Alias)
		if err != nil {
			return nil, err
		}
		out.HeadComment, out.LineComment, out.FootComment = node.HeadComment, node.LineComment, node.FootComment
		return out, nil
	}
	out := *node
	out.Anchor = ""
	content := node.Content
	if node.Kind == yaml.MappingNode {
		var err error
		content, err = spec.MappingPairs(node)
		if err != nil {
			return nil, err
		}
	}
	out.Content = make([]*yaml.Node, 0, len(content))
	for _, child := range content {
		value, err := copyAgentValue(child)
		if err != nil {
			return nil, err
		}
		out.Content = append(out.Content, value)
	}
	return &out, nil
}

// importPortableAgentKey renames a native agent key, such as Gemini's
// `max_turns` or Cursor's `is_background`, to the portable field when
// its value is valid there and the file does not set that field too.
// Any other file comes back unchanged, and sync still reads the native
// key.
//
// When the spec at dst already sets the field under `x-<target>`, the
// imported value goes back there and the spec's shared value is kept,
// so a value meant for one tool does not reach the others. With
// mergeExisting, for a target whose import merges into the spec, the
// spec's other `x-<target>` keys are kept too; otherwise the native file
// holds every key, so only the scoped one is written back.
func importPortableAgentKey(data []byte, dst, target, native, portable string, mergeExisting bool) ([]byte, error) {
	return importer{}.importPortableAgentKey(data, dst, target, native, portable, mergeExisting)
}

func (im importer) importPortableAgentKey(data []byte, dst, target, native, portable string, mergeExisting bool) ([]byte, error) {
	meta, _ := textedit.SplitMdcFrontmatter(data)
	value, set := meta[native]
	if _, both := meta[portable]; !set || both {
		return data, nil
	}
	existing, err := im.readRegular(dst)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read %s: %w", dst, err)
	}
	have, _, _ := markdownSpecFrontmatter(existing)
	custom, _ := have["x-"+target].(map[string]any)
	for _, key := range []string{native, portable} {
		if _, scoped := custom[key]; scoped {
			keep := map[string]any{}
			if mergeExisting {
				keep = custom
			}
			return importScopedAgentValue(data, target, native, portable, key, have, keep)
		}
	}
	var raw string
	switch portable {
	case "maxTurns":
		n, ok := spec.AgentMaxTurns(value)
		if !ok {
			return data, nil
		}
		raw = strconv.Itoa(n)
	case "background":
		b, ok := spec.AgentBackground(value)
		if !ok {
			return data, nil
		}
		raw = strconv.FormatBool(b)
	default:
		return data, nil
	}
	out, err := textedit.RewriteFrontmatterKeys(string(data), []textedit.YAMLKeyRewrite{{Key: native, NewKey: portable, Value: raw}})
	if err != nil {
		return data, nil
	}
	return []byte(out), nil
}

// importScopedAgentValue edits the frontmatter of data in place, keeping
// key order and comments: the native key becomes the spec's shared
// portable value, or goes when the spec has none, and its value moves
// under `x-<target>.<key>`, next to the keys in keep the file does not
// set there itself.
func importScopedAgentValue(data []byte, target, native, portable, key string, have, keep map[string]any) ([]byte, error) {
	text := string(data)
	rest, ok := strings.CutPrefix(text, "---")
	end := strings.Index(rest, "\n---")
	if !ok || end < 0 {
		return data, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(rest[:end]), &doc); err != nil || doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return data, nil
	}
	mapping := doc.Content[0]
	at := -1
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == native {
			at = i
		}
	}
	if at < 0 {
		return data, nil
	}
	value := mapping.Content[at+1]
	if shared, set := have[portable]; set {
		var node yaml.Node
		if err := node.Encode(shared); err != nil {
			return nil, fmt.Errorf("encode %s: %w", portable, err)
		}
		mapping.Content[at].Value = portable
		mapping.Content[at+1] = &node
	} else {
		mapping.Content = append(mapping.Content[:at], mapping.Content[at+2:]...)
	}
	custom := xTargetMapping(mapping, "x-"+target)
	for _, k := range slices.Sorted(maps.Keys(keep)) {
		if k == key || mappingHasKey(custom, k) {
			continue
		}
		var node yaml.Node
		if err := node.Encode(keep[k]); err != nil {
			return nil, fmt.Errorf("encode x-%s.%s: %w", target, k, err)
		}
		custom.Content = append(custom.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: k}, &node)
	}
	setMappingKey(custom, key, value)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, fmt.Errorf("encode %s agent frontmatter: %w", target, err)
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return []byte("---\n" + buf.String() + strings.TrimPrefix(rest[end:], "\n")), nil
}

// xTargetMapping returns the block mapping under key, adding it at the
// end when mapping has none.
func xTargetMapping(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key && mapping.Content[i+1].Kind == yaml.MappingNode {
			mapping.Content[i+1].Style &^= yaml.FlowStyle
			return mapping.Content[i+1]
		}
	}
	block := &yaml.Node{Kind: yaml.MappingNode}
	mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, block)
	return block
}
