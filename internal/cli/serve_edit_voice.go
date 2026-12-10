package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/overview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

func voiceEditField(key string) bool {
	return key == "voice.enabled" || key == "voice.mode" || key == "voice.language"
}

func decodeVoiceEdit(key string, raw json.RawMessage) (any, error) {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("parse %s: %w", key, err)
	}
	_, problems := spec.ParseVoice(map[string]any{strings.TrimPrefix(key, "voice."): value})
	if len(problems) > 0 {
		return nil, errors.New(problems[0])
	}
	if key == "voice.language" {
		language, ok := value.(string)
		if !ok || strings.TrimSpace(language) == "" {
			return nil, errors.New("voice.language must be a non-empty string")
		}
	}
	return value, nil
}

func setVoiceFieldAt(data []byte, root *yaml.Node, key string, value any) ([]byte, error) {
	if root.Anchor != "" || root.Style&yaml.FlowStyle != 0 {
		return nil, errors.New("flow-style or anchored settings are not safely editable")
	}
	var before map[string]any
	if err := yaml.Unmarshal(data, &before); err != nil {
		return nil, err
	}
	if before == nil {
		before = map[string]any{}
	}
	member := strings.TrimPrefix(key, "voice.")
	_, parent := yamlMapValue(root, "voice")
	_, present := overview.SettingsFieldValue(before, key)
	if value == nil && !present {
		return nil, errFieldNotInFile
	}
	var out []byte
	var err error
	switch {
	case parent == nil:
		if _, inherited := before["voice"]; inherited {
			return nil, errors.New("inherited settings are not safely editable")
		}
		out, err = textedit.EditYAMLPair(data, root, "voice", map[string]any{member: value})
	case parent.Kind != yaml.MappingNode || parent.Anchor != "" || parent.Style&yaml.FlowStyle != 0:
		return nil, errors.New("voice must be a plain mapping to edit it")
	case value == nil:
		out, err = removeYAMLPath(data, key)
	default:
		_, node := yamlMapValue(parent, member)
		if node == nil {
			if present {
				return nil, errors.New("inherited settings are not safely editable")
			}
			out, err = textedit.EditYAMLPair(data, parent, member, value)
		} else {
			if node.Kind != yaml.ScalarNode || node.Anchor != "" || node.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
				return nil, errors.New("multi-line, anchored, or non-scalar settings are not safely editable")
			}
			start, end, spanErr := textedit.YAMLScalarSpan(data, node)
			if spanErr != nil {
				return nil, spanErr
			}
			raw, encodeErr := yaml.Marshal(value)
			if encodeErr != nil {
				return nil, encodeErr
			}
			out = textedit.SpliceEditYAML(data, start, end, strings.TrimSpace(string(raw)))
		}
	}
	if err != nil {
		return nil, err
	}
	expected := maps.Clone(before)
	voice, _ := before["voice"].(map[string]any)
	voice = maps.Clone(voice)
	if voice == nil {
		voice = map[string]any{}
	}
	if value == nil {
		delete(voice, member)
	} else {
		voice[member] = value
	}
	if len(voice) == 0 {
		delete(expected, "voice")
	} else {
		expected["voice"] = voice
	}
	var actual map[string]any
	if err := yaml.Unmarshal(out, &actual); err != nil {
		return nil, fmt.Errorf("the edit does not parse: %w", err)
	}
	if actual == nil {
		actual = map[string]any{}
	}
	if !reflect.DeepEqual(expected, actual) {
		return nil, errors.New("the edit changes other values")
	}
	return out, nil
}
