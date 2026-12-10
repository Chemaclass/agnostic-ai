package textedit

import "go.yaml.in/yaml/v3"

func MappingValue(mapping *yaml.Node, key string) *yaml.Node {
	if mapping == nil {
		return nil
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

// SetMappingValue assigns or replaces the value under key in mapping.
// A nil value emits as the YAML scalar `null`, which ResolveMeta treats
// as a deletion marker for the per-target emit (#304).
func SetMappingValue(mapping *yaml.Node, key string, value any) {
	valNode := &yaml.Node{}
	if value == nil {
		valNode.Kind = yaml.ScalarNode
		valNode.Tag = "!!null"
		valNode.Value = "null"
	} else {
		_ = valNode.Encode(value)
	}
	for i := 0; i < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content[i+1] = valNode
			return
		}
	}
	keyNode := &yaml.Node{Kind: yaml.ScalarNode, Value: key}
	mapping.Content = append(mapping.Content, keyNode, valNode)
}

func MappingIndex(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}
