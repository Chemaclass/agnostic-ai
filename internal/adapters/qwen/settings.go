package qwen

import (
	"fmt"
	"maps"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var hookPaths = emit.HookPaths{
	ProjectRootVariable: "QWEN_PROJECT_DIR",
	CommandForm:         emit.HookCommandForm{HandlerListKey: "hooks"},
}

func (Adapter) HookPaths() emit.HookPaths { return hookPaths }

// SettingsEffortLevels lists the values model.reasoningEffort accepts.
func (Adapter) SettingsEffortLevels() []string {
	return []string{"low", "medium", "high", "xhigh", "max"}
}

func emitSettings(sess *emit.Session, b spec.Bundle, cfg *config.Config, dryRun bool) error {
	path := emit.OutputConfFile(cfg, target, defaultSettingsFile)
	mcpPath := emit.OutputMCPFile(cfg, target, path)
	hooksPath := emit.OutputHooksFile(cfg, target, path)
	files := map[string]map[string]any{path: {}}
	model := map[string]any{}
	if name := sess.Notes().SettingsModel(b.Settings, target); name != "" {
		model["name"] = name
	}
	if effort := sess.Notes().SettingsEffortLevel(b.Settings, target, (Adapter{}).SettingsEffortLevels()); effort != "" {
		model["reasoningEffort"] = effort
	}
	if len(model) > 0 {
		files[path]["model"] = model
	}
	if permissions := emit.SettingsPermissions(b.Settings); permissions != nil {
		files[path]["permissions"] = permissions
	}
	sess.Notes().MergeSettingsCustomKeys(files[path], b.Settings, target, "mcpServers", "hooks")
	if files[mcpPath] == nil {
		files[mcpPath] = map[string]any{}
	}
	if servers := buildMCPServers(b.MCPs, sess.Notes()); len(servers) > 0 {
		files[mcpPath]["mcpServers"] = servers
	}
	sess.Notes().MergeSettingsCustomRecordMap(files[mcpPath], b.Settings, target, "mcpServers")
	hooks := b.HooksFor(target)
	if files[hooksPath] == nil {
		files[hooksPath] = map[string]any{}
	}
	if block := buildHooks(sess, hooks, sess.Notes()); len(block) > 0 {
		files[hooksPath]["hooks"] = block
	}
	if native, ok := emit.SettingsCustomKeys(b.Settings, target)["hooks"]; ok {
		files[hooksPath]["hooks"] = sess.Notes().MergeSettingsCustomValue(target, "hooks", files[hooksPath]["hooks"], native)
	}
	for out, keys := range files {
		if out == hooksPath {
			value, ok, err := sess.OwnedEventLists(out, "hooks", keys["hooks"], dryRun, HooksConfigFields...)
			if err != nil {
				return fmt.Errorf("qwen hooks: %w", err)
			}
			if ok {
				keys["hooks"] = value
			} else {
				delete(keys, "hooks")
			}
		}
		if len(keys) == 0 {
			continue
		}
		mergeMCPExclusions(sess, keys, out, dryRun)
		emit.MergeEntriesOf(keys, "mcpServers")
		if err := sess.MergeJSONFileNested(out, keys, []string{"model", "permissions", "hooks", "mcp"}, dryRun); err != nil {
			return err
		}
	}
	if err := sess.MaterializeNeutralHookScripts(hooks, target, emit.HookScriptsDir(target), dryRun); err != nil {
		return err
	}
	for _, h := range hooks {
		commands, _ := emit.HookSourceCommands(h, target)
		for _, command := range commands {
			source, _ := emit.SourceToolFromHookCommand(command)
			if err := sess.MaterializeHookScript(sess.RewriteHookPath(command, target, h.Meta), target, source, dryRun); err != nil {
				return err
			}
		}
	}
	return nil
}

func mergeMCPExclusions(sess *emit.Session, keys map[string]any, path string, dryRun bool) {
	mcp, ok := keys["mcp"].(map[string]any)
	if !ok {
		return
	}
	mcp = maps.Clone(mcp)
	keys["mcp"] = mcp
	raw, held := mcp["excluded"]
	if !held {
		return
	}
	var planned []any
	switch list := raw.(type) {
	case []any:
		planned = list
	case []string:
		for _, value := range list {
			planned = append(planned, value)
		}
	default:
		return
	}
	existing, _ := sess.ExistingJSONObject(path, "mcp", dryRun)["excluded"].([]any)
	merged, claims := sess.MergeOwnedLists(path, []string{"mcp"}, map[string][]any{"excluded": existing}, map[string][]any{"excluded": planned})
	switch {
	case len(merged["excluded"]) == 0:
		mcp["excluded"] = emit.RemoveJSONKey
	case len(claims["excluded"]) == 0:
		mcp["excluded"] = emit.CarriedJSONValue(merged["excluded"])
	default:
		mcp["excluded"] = emit.ClaimedJSONItems(merged["excluded"], claims["excluded"])
	}
}

// HooksConfigFields names the keys under hooks that hold settings, not events.
var HooksConfigFields = []string{"enabled", "disabled", "notifications"}
