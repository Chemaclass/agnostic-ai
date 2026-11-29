package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// OpenCode's own default differs between V1 and V2. Preserve a missing
// native mode through import with the existing per-target delete marker.
func importOpencodeAgentMode(data []byte, dst string) ([]byte, error) {
	mapping, rest, ok := frontmatterNode(data)
	if !ok {
		entry, err := spec.ParseMarkdownBytes(spec.KindAgent, data)
		if err != nil {
			return nil, fmt.Errorf("parse OpenCode agent: %w", err)
		}
		mapping = &yaml.Node{Kind: yaml.MappingNode}
		rest = "---\n\n" + entry.Body
	}
	existing, err := os.ReadFile(dst)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read %s: %w", dst, err)
	}
	have, _, _ := frontmatterNode(existing)
	shared := mappingValue(have, "mode")
	scoped := mappingValue(mappingValue(have, "x-opencode"), "mode")
	mode := mappingValue(mapping, "mode")
	switch {
	case mode == nil:
		// A YAML merge can supply the native mode without a direct key.
		if fields, _ := splitMdcFrontmatter(data); fields["mode"] != nil {
			return data, nil
		}
		markKeyDeleted(mapping, "mode", "opencode")
		if shared != nil {
			setMappingKey(mapping, "mode", shared)
		}
	case scoped != nil:
		setScopedKey(mapping, "mode", "opencode", mode)
		removeOrShare(mapping, "mode", have)
	case existing != nil && shared == nil && mode.Value == "subagent":
		// Sync supplied this default. Keep it out of the shared spec.
		removeMappingKey(mapping, "mode")
	default:
		return data, nil
	}
	return encodeFrontmatter(mapping, rest, "opencode")
}
