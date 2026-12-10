package goose

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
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
		return server
	})
	if skipped > 0 {
		sess.Notes().NoteTargetText(target, spec.KindMCP, skipped,
			"Goose project plugins load enabled stdio servers with a command. Sync skipped other MCP specs.")
	}
	if len(servers) == 0 {
		return false, nil
	}
	manifest, err := MCPExcludingManifestWithAccess(".", filepath.Dir(path), sess.ProjectFileAccess())
	if err != nil {
		return false, err
	}
	if manifest != "" {
		for _, entry := range entries {
			if _, skipped := servers[entry.Name]; skipped {
				sess.RecordSkippedEntry(entry)
				sess.Notes().EntryOmitted(target, spec.KindMCP, entry.Name)
			}
		}
		names := strings.Join(slices.Sorted(maps.Keys(servers)), ", ")
		sess.Notes().NoteTargetText(target, spec.KindMCP, len(servers), fmt.Sprintf(
			"Goose skipped MCP servers %s because %s sets exclusive paths that omit %s. Add ./.mcp.json to that manifest's mcpServers.paths to enable these servers.",
			names, filepath.ToSlash(manifest), filepath.ToSlash(path)))
		return false, nil
	}
	for _, entry := range entries {
		if _, written := servers[entry.Name]; written {
			sess.RecordEntryDestination(path, entry)
		}
	}
	return true, sess.MergeJSONFile(path, map[string]any{"mcpServers": emit.MergeJSONEntriesProtectingUnowned(servers)}, dryRun)
}

// MCPExcludingManifest finds the active manifest when exclusive paths omit the default MCP file.
func MCPExcludingManifest(root, plugin string) (string, error) {
	return MCPExcludingManifestWithAccess(root, plugin, projectfs.Access{})
}

func MCPExcludingManifestWithAccess(root, plugin string, files projectfs.Access) (string, error) {
	for _, filename := range []string{".goose-plugin/plugin.json", ".plugin/plugin.json", "plugin.json"} {
		path := filepath.Join(root, plugin, filename)
		data, err := files.ReadLinkedFile(path, root)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		var manifest struct {
			MCPServers json.RawMessage `json:"mcpServers"`
		}
		if err := json.Unmarshal(data, &manifest); err != nil {
			return "", fmt.Errorf("parse %s: %w", path, err)
		}
		var mcp map[string]any
		if json.Unmarshal(manifest.MCPServers, &mcp) != nil || mcp["exclusive"] != true {
			return "", nil
		}
		for key := range mcp {
			if key != "paths" && key != "exclusive" {
				return "", nil
			}
		}
		for _, component := range emit.PathList(mcp["paths"]) {
			if strings.HasPrefix(component, "./") && !slices.Contains(strings.Split(component, "/"), "..") && filepath.Clean(component) == ".mcp.json" {
				return "", nil
			}
		}
		return path, nil
	}
	return "", nil
}
