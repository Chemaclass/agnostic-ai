package importer

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	zedMainFile  = ".rules"
	zedTasksFile = ".zed/tasks.json"
	ZedSettings  = ".zed/settings.json"
	ZedMCPKey    = "context_servers"
)

// ImportFromZed reads an existing Zed project (`.rules`,
// `.zed/tasks.json`, `.zed/settings.json`, `.agents/skills/`) under root and writes specs
// into the configured source directories.
func (im Importer) ImportFromZed(root string, src config.Sources) error {
	if err := im.mkdirAllSources(root, src.Rules, src.Skills, src.Hooks, src.MCPs); err != nil {
		return err
	}
	rules, err := im.sliceMirroredMainFile(root, zedMainFile, im.importSourcePath(root, src.Rules))
	if err != nil {
		return err
	}
	skills, err := im.importSkillFolders(root, filepath.Join(root, ".agents", "skills"), im.importSourcePath(root, src.Skills))
	if err != nil {
		return err
	}
	hooks, err := im.importZedTasks(root, im.importSourcePath(root, src.Hooks))
	if err != nil {
		return err
	}
	mcps, err := im.importZedContextServers(root, im.importSourcePath(root, src.MCPs))
	if err != nil {
		return err
	}
	if _, err := im.MirrorMainFile(root, zedMainFile); err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindRule: rules, spec.KindSkill: skills, spec.KindHook: hooks, spec.KindMCP: mcps}, "")
	return nil
}

// zedTaskTopLevel are the task keys captured as first-class hook spec
// fields. Any other documented Zed Task field (zed.dev/docs/tasks:
// `cwd`, `env`, `shell`, `reveal`, `hide`, `save`,
// `allow_concurrent_runs`, `use_new_terminal`, `tags`,
// `show_summary`, `show_command`) is preserved under `x-zed` so a sync -> import
// -> sync cycle does not silently drop it (#539).
var zedTaskTopLevel = map[string]bool{"label": true, "command": true, "args": true}

// importZedTasks reads `.zed/tasks.json` and writes one hook yaml per
// task entry. `create_worktree` becomes the portable WorktreeCreate event;
// tasks without it import as OnDemand. The portable hook keeps the full
// invocation, and x-zed keeps the original task command and arguments.
func (im Importer) importZedTasks(root, dstDir string) (int, error) {
	src := filepath.Join(root, zedTasksFile)
	tasks, found, err := readNativeJSONWithImporter[[]map[string]any](im, src, true)
	if err != nil || !found {
		return 0, err
	}
	count := 0
	for i, t := range tasks {
		label, _ := t["label"].(string)
		cmd, _ := t["command"].(string)
		if cmd == "" {
			continue
		}
		args := jsonvalue.StringSlice(t["args"])
		if cmd == "sh" && len(args) == 2 && args[0] == "-c" && args[1] != "" {
			cmd, args = args[1], nil
		}
		name, desc := splitZedTaskLabel(label, i)
		event := "OnDemand"
		worktreeHook := false
		var otherHooks []string
		for _, hook := range jsonvalue.StringSlice(t["hooks"]) {
			if hook == "create_worktree" {
				event = "WorktreeCreate"
				worktreeHook = true
				continue
			}
			otherHooks = append(otherHooks, hook)
		}
		doc := map[string]any{
			"name":    name,
			"event":   event,
			"command": adapters.ExecFormCommand(cmd, args),
		}
		if desc != "" {
			doc["description"] = desc
		}
		DropHookTargetEnv(t, "zed")
		xzed := map[string]any{}
		if args != nil {
			xzed["command"] = cmd
			xzed["args"] = args
		}
		for k, v := range t {
			if zedTaskTopLevel[k] {
				continue
			}
			if k == "hooks" && worktreeHook {
				if len(otherHooks) > 0 {
					xzed[k] = otherHooks
				}
				continue
			}
			xzed[k] = v
		}
		if len(xzed) > 0 {
			doc["x-zed"] = xzed
		}
		if err := im.WriteHookSpecFile(dstDir, name, doc); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

// splitZedTaskLabel reverses the emitter's `<name> — <description>`
// label shape. Falls back to `task-<index>` when the label is empty.
func splitZedTaskLabel(label string, index int) (name, description string) {
	if label == "" {
		return fmt.Sprintf("task-%d", index+1), ""
	}
	if before, after, ok := strings.Cut(label, " — "); ok {
		return slugify(before), strings.TrimSpace(after)
	}
	return slugify(label), ""
}

// importZedContextServers reads `.zed/settings.json` and writes one
// yaml per `context_servers` entry.
//
// Zed documents two server shapes (zed.dev/docs/ai/mcp). A stdio server
// is `command` as a plain string with `args` and `env` as siblings; a
// remote server is `url` with optional `headers`. Both map straight onto
// the cross-tool MCP spec fields.
//
// A nested `command: {path, args, env}` object is also accepted. That is
// the only shape this importer used to read, which meant importing a
// `.zed/settings.json` that agnostic-ai itself emitted dropped every
// stdio server, and remote servers were skipped outright for having no
// `command` key at all (#546).
func (im Importer) importZedContextServers(root, dstDir string) (int, error) {
	src := filepath.Join(root, ZedSettings)
	doc, found, err := readNativeJSONWithImporter[map[string]any](im, src, true)
	if err != nil || !found {
		return 0, err
	}
	servers, ok := doc[ZedMCPKey].(map[string]any)
	if !ok || len(servers) == 0 {
		return 0, nil
	}
	servers, skipped := withoutMCPOAuthCredentials(servers)
	flat, credentials := ZedMCPDocs(servers)
	reportMCPLiteralRefsWithHint(append(skipped, credentials...), "import does not copy a credential into a spec; the server stays in .zed/settings.json", im.output())
	if len(flat) == 0 {
		return 0, nil
	}
	return im.writeMCPYAMLs("zed", flat, dstDir)
}

func ZedMCPDocs(servers map[string]any) (map[string]any, []McpLiteralRef) {
	flat := map[string]any{}
	var skipped []McpLiteralRef
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		raw := servers[name]
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		out := map[string]any{}
		switch cmd := entry["command"].(type) {
		case string:
			// Documented stdio shape: args and env sit beside command.
			if cmd != "" {
				out["command"] = cmd
			}
			if args := jsonvalue.StringSlice(entry["args"]); len(args) > 0 {
				out["args"] = args
			}
			if env, ok := entry["env"].(map[string]any); ok && len(env) > 0 {
				out["env"] = env
			}
		case map[string]any:
			// Legacy nested shape: args and env live inside command.
			if p, ok := cmd["path"].(string); ok && p != "" {
				out["command"] = p
			}
			if args := jsonvalue.StringSlice(cmd["args"]); len(args) > 0 {
				out["args"] = args
			}
			if env, ok := cmd["env"].(map[string]any); ok && len(env) > 0 {
				out["env"] = env
			}
		}
		xzed := map[string]any{}
		if _, hasCmd := out["command"]; !hasCmd {
			// Remote shape: url plus optional headers, no command at all.
			if u, ok := entry["url"].(string); ok && u != "" {
				out["url"] = u
				if h, ok := entry["headers"].(map[string]any); ok && len(h) > 0 {
					out["headers"] = h
				}
			} else {
				if entry["command"] != nil || entry["url"] != nil {
					continue
				}
				settings := entry["settings"]
				var credential bool
				jsonvalue.WalkStrings("", "", settings, func(_, key, value string) {
					credential = credential || credentialSettingValue(key, value)
				})
				if credential {
					skipped = append(skipped, McpLiteralRef{server: name, Field: "settings", LeftOut: true})
					continue
				}
				xzed["settings"] = settings
				out["target"] = "zed"
			}
		}
		if enabled, ok := entry["enabled"].(bool); ok && !enabled {
			out["disabled"] = true
		}
		for _, key := range zedMCPNativeKeys {
			if v, ok := entry[key]; ok {
				xzed[key] = v
			}
		}
		if len(xzed) > 0 {
			out["x-zed"] = xzed
		}
		flat[name] = out
	}
	return flat, skipped
}

// zedMCPNativeKeys are the `context_servers` keys with no portable spec
// field. They ride under `x-zed` and the emitter writes them back.
var zedMCPNativeKeys = []string{"timeout", "oauth", "remote"}
