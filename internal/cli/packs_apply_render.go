package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

func renderPackApply(cfg *config.Config, pack spec.Bundle, targets []string) ([]packApplyMCP, []packApplySkill, []packApplySkip, error) {
	renderCfg := *cfg
	renderCfg.Targets = targets
	roots := packApplySkillRoots(&renderCfg)
	entries := pack.All()
	var mcps []packApplyMCP
	var skills []packApplySkill
	var skips []packApplySkip
	for _, target := range targets {
		a, ok := adapters.Get(target)
		if !ok {
			return nil, nil, nil, fmt.Errorf("%s: packs apply requires a built-in target", target)
		}
		var requested spec.Bundle
		for _, entry := range entries {
			if !entry.EmitsTo(target) {
				continue
			}
			switch entry.Kind {
			case spec.KindMCP:
				requested.MCPs = append(requested.MCPs, entry)
			case spec.KindSkill:
				requested.Skills = append(requested.Skills, entry)
			default:
				skips = append(skips, packApplySkip{target: target, name: entry.Name, reason: fmt.Sprintf("packs apply skips %s specs", entry.Kind)})
			}
		}
		servers, skipped, err := renderPackApplyMCP(&renderCfg, a, requested.MCPs)
		if err != nil {
			return nil, nil, nil, err
		}
		mcps = append(mcps, servers...)
		skips = append(skips, skipped...)
		folders, skipped, err := renderPackApplySkills(&renderCfg, a, roots[target], requested.Skills)
		if err != nil {
			return nil, nil, nil, err
		}
		skills = append(skills, folders...)
		skips = append(skips, skipped...)
	}
	return mcps, skills, skips, nil
}

func packApplyMCPDestination(cfg *config.Config, target string) (path, container string) {
	if target == "copilot" {
		// The VS Code MCP file is merged by the adapter. Copilot CLI has a whole write.
		return ".github/mcp.json", "mcpServers"
	}
	native, ok := projectNativeMCP[target]
	if !ok {
		return "", ""
	}
	switch native.format {
	case "json":
		if native.key != "mcpServers" && native.key != "servers" {
			return "", ""
		}
	case "toml":
		if target != "codex" {
			return "", ""
		}
	default:
		return "", ""
	}
	path = projectNativeMCPPath(target, native, cfg)
	if path == "" {
		return "", ""
	}
	return filepath.ToSlash(filepath.Clean(path)), native.key
}

func packApplySkillRoots(cfg *config.Config) map[string]string {
	roots := map[string]string{}
	for dir, targets := range adapters.SkillDirectoryWriters(cfg) {
		for _, target := range targets {
			roots[target] = filepath.ToSlash(dir)
		}
	}
	return roots
}

func capturePackApply(cfg *config.Config, a adapters.Adapter, b spec.Bundle) ([]adapters.CapturedFile, error) {
	sess := adapters.NewSession(adapters.NewNotes(io.Discard))
	sess.StartWritesOnlyCapture()
	err := emitAdapter(sess, a, b, cfg, true)
	files := sess.StopCapture()
	if err != nil {
		return nil, fmt.Errorf("render %s: %w", a.Name(), err)
	}
	return files, nil
}

func renderPackApplyMCP(cfg *config.Config, a adapters.Adapter, entries []spec.Entry) ([]packApplyMCP, []packApplySkip, error) {
	if len(entries) == 0 {
		return nil, nil, nil
	}
	target := a.Name()
	path, container := packApplyMCPDestination(cfg, target)
	if path == "" || !slices.Contains(a.Capabilities(), spec.KindMCP) {
		return nil, packApplySkippedEntries(entries, target, "", "target has no supported project MCP format"), nil
	}
	if !validPackApplyPath(path) {
		return nil, nil, fmt.Errorf("%s: unsafe project MCP path %q", target, path)
	}
	files, err := capturePackApply(cfg, a, spec.Bundle{MCPs: entries})
	if err != nil {
		return nil, nil, err
	}
	var values map[string]json.RawMessage
	var tables map[string][]byte
	for _, file := range files {
		if file.Merged || filepath.ToSlash(filepath.Clean(file.Path)) != path {
			continue
		}
		if container == "mcp_servers" {
			values, tables, err = packApplyCodexMCP(path, file.Content)
		} else {
			values, err = packApplyJSONMCP(path, file.Content, container)
		}
		if err != nil {
			return nil, nil, err
		}
	}
	var mcps []packApplyMCP
	var skipped []packApplySkip
	for _, entry := range entries {
		value, ok := values[entry.Name]
		if !ok || container == "mcp_servers" && len(tables[entry.Name]) == 0 {
			skipped = append(skipped, packApplySkip{target: target, path: path, name: entry.Name, reason: "adapter did not emit this server in a supported project MCP file"})
			continue
		}
		if packApplyLosesMCPDisabled(entry, target, value) {
			skipped = append(skipped, packApplySkip{target: target, path: path, name: entry.Name, reason: "applying this server would lose its disabled setting"})
			continue
		}
		mcps = append(mcps, packApplyMCP{target: target, path: path, container: container, name: entry.Name, value: value, table: tables[entry.Name]})
	}
	return mcps, skipped, nil
}

func packApplyLosesMCPDisabled(entry spec.Entry, target string, value json.RawMessage) bool {
	disabled, _ := entry.Meta["disabled"].(bool)
	nativeMeta, _ := entry.Meta["x-"+target].(map[string]any)
	nativeDisabled, _ := nativeMeta["disabled"].(bool)
	if !disabled && !nativeDisabled {
		return false
	}
	var server struct {
		Disabled bool  `json:"disabled"`
		Enabled  *bool `json:"enabled"`
	}
	if err := json.Unmarshal(value, &server); err != nil {
		return true
	}
	return !server.Disabled && (server.Enabled == nil || *server.Enabled)
}

func packApplyJSONMCP(path, content, container string) (map[string]json.RawMessage, error) {
	doc, err := parsePackApplyJSON([]byte(content))
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if len(doc) != 1 {
		return nil, nil
	}
	return packApplyMCPValues(path, doc[container])
}

func packApplyCodexMCP(path, content string) (map[string]json.RawMessage, map[string][]byte, error) {
	doc, err := parsePackApplyTOML([]byte(content))
	if err != nil {
		return nil, nil, fmt.Errorf("parse %s: %w", path, err)
	}
	lines := strings.SplitAfter(content, "\n")
	headers, err := textedit.ScanTOMLHeaders(lines)
	if err != nil {
		return nil, nil, fmt.Errorf("scan %s: %w", path, err)
	}
	tables := map[string][]byte{}
	for i, header := range headers {
		if len(header.Key) < 2 || header.Key[0] != "mcp_servers" {
			continue
		}
		end := len(lines)
		if i+1 < len(headers) {
			end = headers[i+1].Line
		}
		name := header.Key[1]
		tables[name] = append(tables[name], strings.Join(lines[header.Line:end], "")...)
	}
	values, err := packApplyMCPValues(path, doc["mcp_servers"])
	return values, tables, err
}

func packApplyMCPValues(path string, value any) (map[string]json.RawMessage, error) {
	values := map[string]json.RawMessage{}
	for name, server := range nativeMCPObjects(value) {
		value, err := json.Marshal(server)
		if err != nil {
			return nil, fmt.Errorf("encode %s server %q: %w", path, name, err)
		}
		values[name] = value
	}
	return values, nil
}

func renderPackApplySkills(cfg *config.Config, a adapters.Adapter, root string, entries []spec.Entry) ([]packApplySkill, []packApplySkip, error) {
	if len(entries) == 0 {
		return nil, nil, nil
	}
	target := a.Name()
	if root == "" || !slices.Contains(a.Capabilities(), spec.KindSkill) {
		return nil, packApplySkippedEntries(entries, target, "", "target has no native skill folder"), nil
	}
	if !validPackApplyPath(root) {
		return nil, nil, fmt.Errorf("%s: unsafe native skills directory %q", target, root)
	}
	want := map[string]string{}
	for _, entry := range entries {
		if !validPackApplyPath(entry.Name) || filepath.Base(entry.Name) != entry.Name {
			return nil, nil, fmt.Errorf("%s: unsafe skill name %q", target, entry.Name)
		}
		scope := filepath.ToSlash(entry.Scope)
		if scope != "" && !validPackApplyPath(scope) {
			return nil, nil, fmt.Errorf("%s: unsafe skill scope %q", target, scope)
		}
		for _, scope := range []string{"", scope} {
			path := filepath.ToSlash(filepath.Join(scope, root, entry.Name))
			want[path] = entry.Name
		}
	}
	files, err := capturePackApply(cfg, a, spec.Bundle{Skills: entries})
	if err != nil {
		return nil, nil, err
	}
	folders := map[string]*packApplySkill{}
	written := map[string]bool{}
	for _, file := range files {
		path := filepath.ToSlash(filepath.Clean(file.Path))
		folder := filepath.ToSlash(filepath.Dir(path))
		if name, ok := want[folder]; ok && filepath.Base(path) == "SKILL.md" && !file.Merged {
			folders[folder] = &packApplySkill{target: target, path: folder}
			written[name] = true
		}
	}
	for _, file := range files {
		path := filepath.ToSlash(filepath.Clean(file.Path))
		for dir := filepath.Dir(path); dir != "." && filepath.IsLocal(dir); dir = filepath.Dir(dir) {
			folder := folders[filepath.ToSlash(dir)]
			if folder == nil {
				continue
			}
			if file.Merged || !validPackApplyPath(path) {
				return nil, nil, fmt.Errorf("%s: unsafe skill asset %q", target, path)
			}
			folder.files = append(folder.files, packApplyAsset{path: path, data: []byte(file.Content), mode: packApplyAssetMode(file.Mode)})
			break
		}
	}
	var skills []packApplySkill
	for _, path := range slices.Sorted(maps.Keys(folders)) {
		folder := folders[path]
		slices.SortFunc(folder.files, func(a, b packApplyAsset) int { return strings.Compare(a.path, b.path) })
		skills = append(skills, *folder)
	}
	var skipped []packApplySkip
	for _, entry := range entries {
		if !written[entry.Name] {
			skipped = append(skipped, packApplySkip{target: target, name: entry.Name, reason: "adapter did not emit this skill in its native skill folder"})
		}
	}
	return skills, skipped, nil
}

func packApplySkippedEntries(entries []spec.Entry, target, path, reason string) []packApplySkip {
	out := make([]packApplySkip, 0, len(entries))
	for _, entry := range entries {
		out = append(out, packApplySkip{target: target, path: path, name: entry.Name, reason: reason})
	}
	return out
}
