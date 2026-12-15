package importer

import (
	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

func preserveOpencodeSkillPolicy(existing, imported *yaml.Node) {
	index := textedit.MappingIndex(existing, "x-opencode")
	if index < 0 {
		return
	}
	original := existing.Content[index+1]
	var values map[string]any
	if original.Decode(&values) != nil || values == nil {
		return
	}
	custom := &yaml.Node{}
	if custom.Encode(values) != nil {
		return
	}
	detachDependents(existing, original)
	textedit.RemoveMappingKey(custom, "disable-model-invocation")
	metadataIndex := textedit.MappingIndex(custom, "metadata")
	if metadataIndex >= 0 {
		metadata := custom.Content[metadataIndex+1]
		if metadata.Kind == yaml.MappingNode {
			textedit.RemoveMappingKey(metadata, "opencode/autoinvoke")
			_, native := textedit.TopLevelPair(imported, "metadata")
			if native != nil {
				native = detachImportOverride(native)
				if native.Kind == yaml.MappingNode {
					for i := 0; i+1 < len(native.Content); i += 2 {
						key, value := native.Content[i], native.Content[i+1]
						prior := textedit.MappingIndex(metadata, key.Value)
						if prior < 0 {
							metadata.Content = append(metadata.Content, key, value)
						} else {
							metadata.Content[prior+1] = value
						}
					}
				}
			}
			if len(metadata.Content) == 0 {
				textedit.RemoveMappingKey(custom, "metadata")
			}
		} else {
			textedit.RemoveMappingKey(custom, "metadata")
		}
	}
	if len(custom.Content) == 0 {
		textedit.RemoveMappingKey(existing, "x-opencode")
	} else {
		existing.Content[index+1] = custom
	}
}

func detachDependents(existing, replaced *yaml.Node) {
	removed := map[*yaml.Node]bool{}
	var collect func(*yaml.Node)
	collect = func(node *yaml.Node) {
		removed[node] = true
		for _, child := range node.Content {
			collect(child)
		}
	}
	collect(replaced)
	var detach func(*yaml.Node)
	detach = func(node *yaml.Node) {
		for i, child := range node.Content {
			if child.Kind == yaml.AliasNode && removed[child.Alias] {
				node.Content[i] = detachImportOverride(child)
			} else {
				detach(child)
			}
		}
	}
	detach(existing)
}
