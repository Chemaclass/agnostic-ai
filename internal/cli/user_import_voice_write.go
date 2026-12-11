package cli

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/filetxn"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

type importedVoiceUpdate struct {
	before filetxn.Snapshot
	data   []byte
}

func snapshotImportedUserSettings(source string) (*filetxn.Snapshot, error) {
	path := filepath.Join(source, userImportSettingsSpec)
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return &filetxn.Snapshot{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, nil
	}
	before, err := filetxn.ReadSnapshot(path, projectfs.ReadWhole)
	if err != nil {
		return nil, err
	}
	return &before, nil
}

func stageImportedUserVoice(source, stage string, doc map[string]any, before *filetxn.Snapshot, settings []spec.Entry) (*importedVoiceUpdate, error) {
	if _, present := doc[voiceField]; !present {
		return nil, nil
	}
	path := filepath.Join(source, userImportSettingsSpec)
	if before != nil {
		if err := before.Check(path, projectfs.ReadWhole); err != nil {
			return nil, err
		}
		name := "imported"
		if before.Info() != nil {
			entry, err := spec.ParseYAMLBytes(spec.KindSettings, before.Data())
			if err != nil {
				return nil, fmt.Errorf("parse %s: %w", path, err)
			}
			if entry.Name != "" {
				name = entry.Name
			}
		}
		compatible := importedVoiceLayerCompatible(settings, name, doc)
		if !importedVoiceDestinationAvailable(settings, name, path, before.Info() != nil) {
			compatible = false
		}
		if before.Info() == nil && compatible {
			return nil, nil
		}
		if before.Info() != nil && compatible {
			merged, added, err := appendImportedUserVoice(path, before.Data(), doc)
			if err != nil {
				return nil, err
			}
			if added {
				return &importedVoiceUpdate{before: *before, data: merged}, nil
			}
		}
	}
	voice := map[string]any{voiceField: doc[voiceField]}
	delete(doc, voiceField)
	for _, key := range []string{"target", "targets", "target-exclude", "targets-exclude"} {
		if value, present := doc[key]; present {
			voice[key] = value
			delete(doc, key)
		}
	}
	name, err := unusedImportedVoicePath(source, settings)
	if err != nil {
		return nil, err
	}
	return nil, stageUserSettingsDoc(stage, name, voice)
}

func importedVoiceDestinationAvailable(settings []spec.Entry, name, path string, exists bool) bool {
	for _, entry := range settings {
		if entry.Name != name {
			continue
		}
		for current := &entry; current != nil; current = current.Base {
			if exists {
				if filepath.Clean(current.Path) == filepath.Clean(path) {
					return true
				}
			} else if current.Layer != "user-local" {
				return false
			}
		}
	}
	return !exists
}

func importedVoiceLayerCompatible(settings []spec.Entry, name string, doc map[string]any) bool {
	for _, entry := range settings {
		if entry.Name != name || entry.Layer != "user-local" {
			continue
		}
		local := entry.LocalMeta
		if entry.Base == nil {
			local = entry.Meta
		}
		if _, present := local[voiceField]; present {
			return false
		}
		merged := make(map[string]any, len(doc))
		maps.Copy(merged, doc)
		for _, key := range []string{"target", "targets", "target-exclude", "targets-exclude"} {
			if value, present := local[key]; present {
				if value == nil {
					delete(merged, key)
				} else {
					merged[key] = value
				}
			}
		}
		want, effective := spec.Entry{Meta: doc}, spec.Entry{Meta: merged}
		for _, target := range userTargetNames() {
			if want.EmitsTo(target) != effective.EmitsTo(target) {
				return false
			}
		}
	}
	return true
}

func unusedImportedVoicePath(source string, settings []spec.Entry) (string, error) {
	for i := 1; ; i++ {
		name := "imported-voice"
		if i > 1 {
			name = fmt.Sprintf("%s-%d", name, i)
		}
		if slices.ContainsFunc(settings, func(entry spec.Entry) bool { return entry.Name == name }) {
			continue
		}
		occupied := false
		for _, root := range []string{source, filepath.Join(source, "local")} {
			for _, ext := range []string{".yaml", ".yml"} {
				path := filepath.Join(root, "settings", name+ext)
				if _, err := os.Lstat(path); err == nil {
					occupied = true
				} else if !os.IsNotExist(err) {
					return "", fmt.Errorf("%s: %w", path, err)
				}
			}
		}
		if !occupied {
			return filepath.ToSlash(filepath.Join("settings", name+".yaml")), nil
		}
	}
}

func appendImportedUserVoice(path string, existing []byte, staged map[string]any) ([]byte, bool, error) {
	var have map[string]any
	if err := yaml.Unmarshal(existing, &have); err != nil {
		return nil, false, fmt.Errorf("parse %s: %w", path, err)
	}
	if _, present := have[voiceField]; present {
		return nil, false, nil
	}
	for _, key := range []string{"target", "targets", "target-exclude", "targets-exclude", "model", "effort"} {
		if value, present := staged[key]; present || key != "model" && key != "effort" {
			if !jsonvalue.SameSetting(have[key], value) {
				return nil, false, nil
			}
		}
	}
	root, err := textedit.YAMLDocument(existing)
	if err != nil {
		return nil, false, nil
	}
	merged, err := textedit.EditYAMLPair(existing, root, voiceField, staged[voiceField])
	if err != nil {
		return nil, false, nil
	}
	var after map[string]any
	if err := yaml.Unmarshal(merged, &after); err != nil || !jsonvalue.SameSetting(after[voiceField], staged[voiceField]) {
		return nil, false, nil
	}
	delete(after, voiceField)
	if len(have) > 0 && !jsonvalue.SameSetting(have, after) {
		return nil, false, nil
	}
	return merged, true, nil
}
