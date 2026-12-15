package cli

import (
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/antigravity"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func stageUserAntigravityHooks(path, stage string, have []spec.Entry, warn io.Writer) error {
	im := importer.Importer{Files: cliImportFiles()}
	data, found, err := im.ReadNativeJSONBytes(path, false)
	if err != nil || !found {
		return err
	}
	definitions, err := settingsValues(path, flatJSONFormat, data)
	if err != nil {
		return err
	}
	dst := filepath.Join(stage, "hooks")
	for _, name := range slices.Sorted(maps.Keys(definitions)) {
		if slices.ContainsFunc(have, func(h spec.Entry) bool { return h.Name == name }) {
			continue
		}
		definition, _ := definitions[name].(map[string]any)
		meta, reason := importAntigravityHomeHook(name, definition, filepath.Join(filepath.Dir(path), "hooks"))
		if reason != "" {
			if _, err := fmt.Fprintf(warn, "warning: %s: skipped hook %q; %s\n", path, name, reason); err != nil {
				return err
			}
			continue
		}
		if projectfs.FileExists(filepath.Join(dst, name+".yaml")) {
			if _, err := fmt.Fprintf(warn, "warning: %s: skipped hook %q; another target's hook already uses that name\n", path, name); err != nil {
				return err
			}
			continue
		}
		if err := im.ImportMkdirAll(dst); err != nil {
			return fmt.Errorf("create %s: %w", dst, err)
		}
		if err := im.WriteHookSpecFile(dst, name, meta); err != nil {
			return err
		}
	}
	return nil
}

func importAntigravityHomeHook(name string, definition map[string]any, scriptsDir string) (map[string]any, string) {
	const cannotImport = "its fields cannot be imported without changing behavior"
	if err := spec.ValidateName(spec.KindHook, name); err != nil {
		return nil, "the native name is not a valid hook spec name"
	}
	event, group, handlers := antigravityHomeHookParts(definition)
	if len(handlers) == 0 {
		return nil, cannotImport
	}
	meta := map[string]any{"name": name, "event": event, "target": "antigravity"}
	if definition["enabled"] == false {
		meta["disabled"] = true
	}
	if matcher, _ := group["matcher"].(string); matcher != "" {
		meta["matcher"] = matcher
	}
	commands := make([]string, 0, len(handlers))
	for _, raw := range handlers {
		handler, _ := raw.(map[string]any)
		command, _ := handler["command"].(string)
		if command == "" {
			return nil, cannotImport
		}
		if preview.CommandCredentialDetected(command) || importer.ClaudeWebhookURL(command) {
			return nil, "command holds a credential"
		}
		if len(commands) == 0 && handler["timeout"] != nil {
			meta["timeout"] = handler["timeout"]
		}
		commands = append(commands, command)
	}
	if len(commands) == 1 {
		meta["command"] = commands[0]
	} else {
		meta["command"] = commands
	}
	entry := spec.Entry{Kind: spec.KindHook, Name: name, Meta: meta}
	rendered := antigravity.UserHookDefinitions([]spec.Entry{entry}, filepath.ToSlash(scriptsDir), adapters.DiscardNotes)[name]
	if !sameAntigravityHomeHook(rendered, definition) {
		return nil, cannotImport
	}
	return meta, ""
}
