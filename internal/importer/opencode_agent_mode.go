package importer

import (
	"errors"
	"fmt"
	"io/fs"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// OpenCode's own default differs between V1 and V2. Preserve a missing
// native mode through import with the existing per-target delete marker.
func (im Importer) importOpencodeAgentMode(data []byte, dst string) ([]byte, error) {
	mapping, rest, err := agentImportFrontmatter(data)
	if err != nil {
		return nil, fmt.Errorf("parse OpenCode agent: %w", err)
	}
	if mapping == nil {
		entry, err := spec.ParseMarkdownBytes(spec.KindAgent, data)
		if err != nil {
			return nil, fmt.Errorf("parse OpenCode agent: %w", err)
		}
		mapping = &yaml.Node{Kind: yaml.MappingNode}
		rest = "---\n\n" + entry.Body
	}
	existing, err := im.readRegular(dst)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read %s: %w", dst, err)
	}
	have, _, err := agentImportFrontmatter(existing)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", dst, err)
	}
	shared := textedit.MappingValue(have, "mode")
	scoped := textedit.MappingValue(textedit.MappingValue(have, "x-opencode"), "mode")
	mode := textedit.MappingValue(mapping, "mode")
	switch {
	case mode == nil:
		markKeyDeleted(mapping, "mode", "opencode")
		if shared != nil {
			setMappingKey(mapping, "mode", shared)
		}
	case scoped != nil:
		setScopedKey(mapping, "mode", "opencode", mode)
		removeOrShare(mapping, "mode", have)
	case existing != nil && shared == nil && mode.Value == "subagent":
		// Sync supplied this default. Keep it out of the shared spec.
		textedit.RemoveMappingKey(mapping, "mode")
	default:
		return data, nil
	}
	return encodeFrontmatter(mapping, rest, "opencode")
}
