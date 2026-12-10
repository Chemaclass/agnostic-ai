package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	warpMainFile     = "AGENTS.md"
	warpWorkflowsDir = ".warp/workflows"
	warpMCPFile      = ".warp/.mcp.json"
	warpMCPKey       = "mcpServers"
)

// warpSkillsDirs follows the documented compatible roots, keeping the
// current emission directory first for collisions at the same scope.
var warpSkillsDirs = []string{
	".agents/skills", ".warp/skills", ".claude/skills", ".codex/skills",
	".cursor/skills", ".gemini/skills", ".copilot/skills", ".factory/skills",
	".github/skills", ".opencode/skills", ".kiro/skills",
}

// importFromWarp reads an existing Warp project (AGENTS.md,
// `.warp/workflows/`, `.warp/.mcp.json`, and compatible skill directories)
// under root and writes specs into the configured source directories.
func importFromWarp(root string, src config.Sources) error {
	return importFromWarpWithAccess(root, src, projectfs.Access{})
}

func importFromWarpWithAccess(root string, src config.Sources, files projectfs.Access) error {
	im := importer{files: files}
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.MCPs); err != nil {
		return err
	}
	rules, err := sliceMirroredMainFileWithAccess(root, warpMainFile, importSourcePath(root, src.Rules), files)
	if err != nil {
		return err
	}
	agents, err := im.importWarpWorkflows(root, importSourcePath(root, src.Agents))
	if err != nil {
		return err
	}
	skills, err := im.importScopedSkillFoldersFrom(root, warpSkillsDirs, importSourcePath(root, src.Skills))
	if err != nil {
		return err
	}
	mcps, err := im.importWarpMCP(root, importSourcePath(root, src.MCPs))
	if err != nil {
		return err
	}
	if _, err := mirrorMainFileWithAccess(root, warpMainFile, files); err != nil {
		return err
	}
	printImportSummary(importKindCounts{spec.KindRule: rules, spec.KindAgent: agents, spec.KindSkill: skills, spec.KindMCP: mcps}, "")
	return nil
}

// importWarpWorkflows reads `.warp/workflows/*.yaml` and writes one
// agent spec per workflow into dstDir. The workflow `command` field
// becomes the agent body; `description` and `tags` survive in frontmatter.
func importWarpWorkflows(root, dstDir string) (int, error) {
	return importer{}.importWarpWorkflows(root, dstDir)
}

func (im importer) importWarpWorkflows(root, dstDir string) (int, error) {
	src := filepath.Join(root, warpWorkflowsDir)
	entries, err := os.ReadDir(src)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", src, err)
	}
	count := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".yaml") && !strings.HasSuffix(name, ".yml") {
			continue
		}
		full := filepath.Join(src, name)
		data, err := im.readRegular(full)
		if err != nil {
			return count, fmt.Errorf("read %s: %w", full, err)
		}
		var doc map[string]any
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return count, fmt.Errorf("parse %s: %w", full, err)
		}
		agentName, _ := doc["name"].(string)
		if spec.ValidateName(spec.KindAgent, agentName) != nil {
			agentName = strings.TrimSuffix(strings.TrimSuffix(name, ".yml"), ".yaml")
		}
		body, _ := doc["command"].(string)
		desc, _ := doc["description"].(string)
		tags := stringSliceFromAny(doc["tags"])
		out := filepath.Join(dstDir, agentName+".md")
		if err := im.writeWarpAgentMD(out, agentName, desc, tags, body, doc); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

// importWarpMCP reads `.warp/.mcp.json` and writes one yaml per
// `mcpServers.<name>` entry into dstDir, renaming Warp's own
// `working_directory` field back to the spec's cross-tool `cwd` (#606).
// No-op when the file is absent.
func (im importer) importWarpMCP(root, dstDir string) (int, error) {
	servers, err := im.readJSONMapAt(filepath.Join(root, warpMCPFile), warpMCPKey)
	if err != nil || len(servers) == 0 {
		return 0, err
	}
	normalized := map[string]any{}
	for name, raw := range servers {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		normalized[name] = normalizeWarpMCPEntry(entry)
	}
	return im.writeMCPYAMLs("warp", normalized, dstDir)
}

// normalizeWarpMCPEntry maps `.warp/.mcp.json`'s `working_directory` key
// (docs.warp.dev/agents/capabilities/mcp) back onto the spec's
// cross-tool `cwd` field, so a sync -> import -> sync cycle converges
// instead of producing a spec with a `working_directory` key no other
// target's adapter reads. Every other field passes through unchanged,
// same as writeMCPYAMLs applies for every target with no per-field
// remap: this adapter's buildMCPServer has no `x-warp` passthrough for
// unmapped fields, so there is nothing else to normalize here yet.
func normalizeWarpMCPEntry(entry map[string]any) map[string]any {
	out := make(map[string]any, len(entry))
	for k, v := range entry {
		if k == "working_directory" {
			out["cwd"] = v
			continue
		}
		out[k] = v
	}
	return out
}

// warpWorkflowTopLevel are the workflow keys captured as first-class
// agent frontmatter fields (or the body). Any other documented workflow
// field (docs.warp.dev/terminal/entry/yaml-workflows: `shells`,
// `arguments`, `source_url`, `author`, `author_url`, ...) is preserved
// under `x-warp` so a sync -> import -> sync cycle does not silently
// drop it (#538).
var warpWorkflowTopLevel = map[string]bool{
	"name": true, "command": true, "description": true, "tags": true,
}

// writeWarpAgentMD writes an imported Warp workflow as an agent spec.
// Keeps the historic name/description/tags frontmatter shape (tags in
// flow style) byte-compatible with writeAgentMD's output, then appends
// any other workflow field under `x-warp` so it survives the round-trip.
func (im importer) writeWarpAgentMD(path, name, description string, tags []string, body string, doc map[string]any) error {
	xwarp := map[string]any{}
	for k, v := range doc {
		if warpWorkflowTopLevel[k] {
			continue
		}
		xwarp[k] = v
	}
	fm := map[string]any{"name": name}
	if description != "" {
		fm["description"] = description
	}
	if len(tags) > 0 {
		fm["tags"] = tags
	}
	if len(xwarp) > 0 {
		fm["x-warp"] = xwarp
	}
	raw, err := marshalOrderedFrontmatter(fm, []string{"name", "description", "tags"}, "x-warp")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", name, err)
	}
	out := "---\n" + string(raw) + "---\n\n" + strings.TrimRight(body, "\n") + "\n"
	if err := im.importWriteSpecMarkdown(path, []byte(out), 0o644, slicedAgentFields); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// marshalOrderedFrontmatter renders fm as YAML with order's keys first
// (skipping any absent from fm), then trailing last (skipping if
// absent). `tags`, when present, renders in flow style (`[a, b]`) to
// match the historic Warp import format. import_codex_native.go's
// marshalAgentFrontmatter serves the same purpose for codex's larger,
// claude-shaped key set; this stays local since warp's key set is
// small and fixed.
func marshalOrderedFrontmatter(fm map[string]any, order []string, trailing string) ([]byte, error) {
	root := &yaml.Node{Kind: yaml.MappingNode}
	add := func(key string) error {
		val, ok := fm[key]
		if !ok {
			return nil
		}
		keyNode := &yaml.Node{Kind: yaml.ScalarNode, Value: key}
		valNode := &yaml.Node{}
		if err := valNode.Encode(val); err != nil {
			return err
		}
		if key == "tags" {
			valNode.Style = yaml.FlowStyle
		}
		root.Content = append(root.Content, keyNode, valNode)
		return nil
	}
	for _, k := range order {
		if err := add(k); err != nil {
			return nil, err
		}
	}
	if err := add(trailing); err != nil {
		return nil, err
	}
	return yaml.Marshal(root)
}
