package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// groupedHookEntry is the inner hook object every claude-style grouped
// hook file carries: `{type, command, timeout}` inside a
// `{matcher, hooks: [...]}` group, itself inside a map keyed by event
// name. Claude's own settings.json carries a dozen more keys, which
// importClaudeHooks reads through claudehooks.CommandEntry; trae and
// goose document only these three, so reading more would invent fields
// their vendors never write.
type groupedHookEntry struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

// sortedHookEvents returns the event keys of a decoded hook map in a
// stable order, so re-importing the same file writes the same specs in
// the same order every time.
func sortedHookEvents[T any](byEvent map[string][]T) []string {
	events := make([]string, 0, len(byEvent))
	for event := range byEvent {
		events = append(events, event)
	}
	slices.Sort(events)
	return events
}

// Salt keeps specs with identical commands but different settings distinct.
func (im importer) writeGroupedHookSpecSalted(dstDir, target, event, matcher, salt string, entries []groupedHookEntry, extra map[string]any) (int, error) {
	return im.writeGroupedHookSpecWithPrefix(dstDir, target, event, matcher, "", salt, entries, extra)
}

func (im importer) writeGroupedHookSpecWithPrefix(dstDir, target, event, matcher, prefix, salt string, entries []groupedHookEntry, extra map[string]any) (int, error) {
	var commands []string
	timeout := 0
	commandRegex := ""
	if native, ok := extra["x-"+target].(map[string]any); ok && target == "factory" {
		commandRegex, _ = native["commandRegex"].(string)
	}
	for _, h := range entries {
		if h.Type != "" && h.Type != "command" {
			continue
		}
		h.Command = adapters.StripHookTargetExport(h.Command, target)
		if h.Command == "" || importLocal.dropsHookCommandFiltered(target, event, matcher, h.Command, commandRegex) {
			continue
		}
		commands = append(commands, h.Command)
		if h.Timeout != 0 && timeout == 0 {
			timeout = h.Timeout
		}
	}
	if len(commands) == 0 {
		return 0, nil
	}
	nameParts := commands
	if salt != "" {
		nameParts = append(slices.Clone(commands), salt)
	}
	name := prefix + hookSpecName(event, matcher, nameParts)
	doc := map[string]any{
		"name":    name,
		"event":   event,
		"matcher": matcher,
		"target":  target,
	}
	if len(commands) == 1 {
		doc["command"] = commands[0]
	} else {
		doc["command"] = commands
	}
	if timeout != 0 {
		doc["timeout"] = timeout
	}
	maps.Copy(doc, extra)
	if err := im.writeHookSpecFile(dstDir, name, doc); err != nil {
		return 0, err
	}
	return 1, nil
}

func writeHookSpecFile(dstDir, name string, doc map[string]any) error {
	return importer{}.writeHookSpecFile(dstDir, name, doc)
}

func (im importer) writeHookSpecFile(dstDir, name string, doc map[string]any) error {
	if err := spec.ValidateName(spec.KindHook, name); err != nil {
		return fmt.Errorf("import hook: %w", err)
	}
	raw, err := marshalImportedHook(doc)
	if err != nil {
		return fmt.Errorf("marshal hook %s: %w", name, err)
	}
	path := filepath.Join(dstDir, name+".yaml")
	if err := im.importWriteFile(path, raw, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// importHookConfig is the config of the project the running import
// writes into, or nil. Sequential use only, like importLocal.
var importHookConfig *config.Config

// marshalImportedHook marshals an imported hook spec with on: and match:
// in place of event: and matcher: where the hooks-portable-events
// migration would rewrite it: the portable form gives every configured
// target the hook reaches the same native event and matcher. Elsewhere
// it keeps the native names. The keys stay where the native ones sort,
// so the file reads as import and migrate in a row would leave it.
func marshalImportedHook(doc map[string]any) ([]byte, error) {
	raw, err := yaml.Marshal(doc)
	if err != nil || importHookConfig == nil {
		return raw, err
	}
	h, err := spec.ParseYAMLBytes(spec.KindHook, raw)
	if err != nil {
		return raw, nil
	}
	form, reason := portableFormOf(h, hookMigrationTargets(importHookConfig, h))
	if reason != "" {
		return raw, nil
	}
	portable, err := textedit.RewriteTopLevelYAMLKeys(string(raw), form.rewrites())
	if err != nil {
		return raw, nil
	}
	return []byte(portable), nil
}

// readEventKeyedHooks decodes a standalone hooks.json into its event
// map. Factory keys the file directly by event name, OpenHands accepts
// that and the Claude `{"hooks": {...}}` wrapper, so both shapes read
// here. A missing file returns nil.
func readEventKeyedHooks[T any](im importer, path string) (map[string][]T, error) {
	data, found, err := im.readNativeJSONBytes(path, false)
	if err != nil || !found {
		return nil, err
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if wrapped, ok := top["hooks"]; ok && bytes.HasPrefix(bytes.TrimSpace(wrapped), []byte("{")) {
		data = wrapped
	}
	var byEvent map[string][]T
	if err := json.Unmarshal(data, &byEvent); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return byEvent, nil
}

// dropHookTargetEnv removes the target variable sync adds to a native
// hook's `env` map, and the map itself when nothing else is left, so an
// import does not copy it into the spec.
func dropHookTargetEnv(native map[string]any, target string) {
	env, ok := native["env"].(map[string]any)
	if !ok {
		return
	}
	if env = adapters.WithoutHookTarget(env, any(target)); env == nil {
		delete(native, "env")
		return
	}
	native["env"] = env
}
