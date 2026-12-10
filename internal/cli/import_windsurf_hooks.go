package cli

import (
	"maps"
	"path/filepath"
	"slices"
)

// windsurfHookGroup mirrors one `{matcher, hooks}` object in a
// `.devin/hooks.v1.json` event array.
type windsurfHookGroup struct {
	Matcher string              `json:"matcher"`
	Hooks   []windsurfHookEntry `json:"hooks"`
}

type windsurfHookEntry struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Prompt  string `json:"prompt"`
	Timeout int    `json:"timeout"`
}

// importWindsurfHooks reads `.devin/hooks.v1.json` and writes one yaml
// per matcher group into dstDir. Unlike Claude Code, Codex, and
// OpenHands, the file carries no `"hooks"` wrapper key: "the hooks
// object is the entire file" (docs.devin.ai/cli/extensibility/hooks/
// overview), so this decodes straight into a `map[string][]
// windsurfHookGroup` rather than reusing claudehooks.Settings. A
// `type: prompt` entry (no `command`) imports with `type: prompt` and
// `prompt: <text>` on the spec instead of `command:`, since
// agnostic-ai's generic hook spec has no dedicated prompt field.
// No-op when the file is absent.
func importWindsurfHooks(root, dstDir string) (int, error) {
	return importer{}.importWindsurfHooks(root, dstDir)
}

func (im importer) importWindsurfHooks(root, dstDir string) (int, error) {
	src := filepath.Join(root, windsurfHooksFile)
	doc, found, err := readNativeJSONWithImporter[map[string][]windsurfHookGroup](im, src, false)
	if err != nil || !found {
		return 0, err
	}
	if len(doc) == 0 {
		return 0, nil
	}
	events := slices.Sorted(maps.Keys(doc))

	count := 0
	for _, event := range events {
		for _, g := range doc[event] {
			n, err := im.writeWindsurfHookGroup(dstDir, event, g)
			if err != nil {
				return count, err
			}
			count += n
		}
	}
	return count, nil
}

// writeWindsurfHookGroup writes one spec per distinct type inside a
// matcher group: every command-type entry collapses into a single
// `command:` list spec (same collapsing rule claude/codex apply), and
// every prompt-type entry writes its own spec, since two prompts
// sharing a matcher are not one logical hook.
func (im importer) writeWindsurfHookGroup(dstDir, event string, g windsurfHookGroup) (int, error) {
	count := 0
	var commands []string
	var timeout int
	for _, h := range g.Hooks {
		switch h.Type {
		case "prompt":
			if h.Prompt == "" {
				continue
			}
			name := hookSpecName(event, g.Matcher, []string{"prompt:" + h.Prompt})
			docMap := map[string]any{
				"name":    name,
				"event":   event,
				"matcher": g.Matcher,
				"type":    "prompt",
				"prompt":  h.Prompt,
				"target":  "windsurf",
			}
			if h.Timeout != 0 {
				docMap["timeout"] = h.Timeout
			}
			if err := im.writeHookSpecFile(dstDir, name, docMap); err != nil {
				return count, err
			}
			count++
		default:
			if h.Command == "" || im.guardScope().local.dropsHookCommand("windsurf", event, g.Matcher, h.Command) {
				continue
			}
			commands = append(commands, h.Command)
			if h.Timeout != 0 && timeout == 0 {
				timeout = h.Timeout
			}
		}
	}
	if len(commands) == 0 {
		return count, nil
	}
	name := hookSpecName(event, g.Matcher, commands)
	docMap := map[string]any{
		"name":    name,
		"event":   event,
		"matcher": g.Matcher,
		"target":  "windsurf",
	}
	if len(commands) == 1 {
		docMap["command"] = commands[0]
	} else {
		docMap["command"] = commands
	}
	if timeout != 0 {
		docMap["timeout"] = timeout
	}
	if err := im.writeHookSpecFile(dstDir, name, docMap); err != nil {
		return count, err
	}
	return count + 1, nil
}
