package goose

import (
	"fmt"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func ProjectMCPPath(cfg *config.Config) (path, root string, err error) {
	if cfg == nil {
		return "", "", nil
	}
	path = emit.OutputMCPFile(cfg, target, "")
	if path == "" {
		return "", "", nil
	}
	root = emit.PluginRootOf(path, map[string]bool{".mcp.json": true})
	if root == "" {
		return "", "", fmt.Errorf("goose: outputs.goose.mcp-file %q must be .agents/plugins/<name>/.mcp.json", path)
	}
	return path, root, nil
}

func (Adapter) MCPLaunchView() emit.MCPLaunchView { return emit.MCPLaunchView{Resolved: true} }

func emitProjectMCP(sess *emit.Session, entries []spec.Entry, path string, dryRun bool) (bool, error) {
	var skipped int
	servers := emit.MCPServersBy(entries, func(entry spec.Entry) map[string]any {
		meta := emit.ResolveMeta(entry.Meta, target)
		transport, _ := meta["type"].(string)
		command, _ := meta["command"].(string)
		disabled, _ := meta["disabled"].(bool)
		if disabled || strings.TrimSpace(command) == "" || (transport != "" && transport != "stdio" && transport != "local") {
			skipped++
			sess.RecordSkippedEntry(entry)
			sess.Notes().EntryOmitted(target, spec.KindMCP, entry.Name)
			return nil
		}
		server := map[string]any{"command": command}
		if args := emit.StringSlice(meta["args"]); len(args) > 0 {
			server["args"] = args
		}
		if env := emit.StringMap(meta["env"]); len(env) > 0 {
			server["env"] = env
		}
		if cwd, _ := meta["cwd"].(string); cwd != "" {
			server["cwd"] = cwd
		}
		sess.RecordEntryDestination(path, entry)
		return server
	})
	if skipped > 0 {
		sess.Notes().NoteTargetText(target, spec.KindMCP, skipped,
			"Goose project plugins load enabled stdio servers with a command. Sync skipped other MCP specs.")
	}
	if len(servers) == 0 {
		return false, nil
	}
	return true, sess.MergeJSONFile(path, map[string]any{"mcpServers": emit.MergeJSONEntriesProtectingUnowned(servers)}, dryRun)
}
