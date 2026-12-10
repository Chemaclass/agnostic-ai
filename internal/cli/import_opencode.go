package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var (
	// opencodeEntryPointFile is the file OpenCode's instruction lookup
	// walks up for (docs.opencode.ai/docs/rules, and `fs.up({ targets:
	// ["AGENTS.md"] })` in the vendor's
	// packages/core/src/instruction-context.ts on branch `dev`), and
	// where `sync` writes opencode's entry point since #623.
	opencodeEntryPointFile = "AGENTS.md"
	// opencodeLegacyEntryPointFile is the pre-#623 path. `sync` no
	// longer writes it and sweeps a managed copy, but a project that
	// has not re-synced still keeps its rules there, so import falls
	// back to it rather than dropping them.
	opencodeLegacyEntryPointFile = filepath.Join(".opencode", "AGENTS.md")
	opencodeAgentsDir            = filepath.Join(".opencode", "agents")
	opencodeSkillsDir            = filepath.Join(".opencode", "skills")
	opencodeCommandsDir          = filepath.Join(".opencode", "commands")
	// OpenCode still reads the singular folders. Sync writes the plural
	// ones, so their copy of a name wins.
	opencodeLegacyAgentsDir   = filepath.Join(".opencode", "agent")
	opencodeLegacyCommandsDir = filepath.Join(".opencode", "command")
)

// opencodeMainFile returns the single entry-point import reads rules and
// the shared body from: the root `AGENTS.md` when present, else the
// pre-#623 `.opencode/AGENTS.md`. Reading one and not both keeps a
// project that carries both from slicing the same rules twice.
func opencodeMainFile(root string) string {
	if _, err := os.Stat(filepath.Join(root, opencodeEntryPointFile)); err == nil {
		return opencodeEntryPointFile
	}
	if _, err := os.Stat(filepath.Join(root, opencodeLegacyEntryPointFile)); err == nil {
		return opencodeLegacyEntryPointFile
	}
	return opencodeEntryPointFile
}

const (
	opencodeMCPFile = "opencode.json"
	opencodeMCPKey  = "mcp"
)

// importFromOpencode reads an existing OpenCode (SST) project
// (`AGENTS.md` or the pre-#623 `.opencode/AGENTS.md`,
// `.opencode/agents/` or `agent/`, `.opencode/skills/`, `.claude/skills/`,
// `.agents/skills/`, `.opencode/commands/` or `command/`,
// `opencode.json`) under root and writes specs into the configured
// source directories.
func importFromOpencode(root string, src config.Sources) error {
	return importFromOpencodeWithAccess(root, src, projectfs.Access{})
}

func importFromOpencodeWithAccess(root string, src config.Sources, files projectfs.Access) error {
	im := importer{files: files}
	for _, dir := range []string{opencodeLegacyAgentsDir, opencodeAgentsDir, opencodeLegacyCommandsDir, opencodeCommandsDir} {
		if err := warnOpencodeNestedMarkdown(root, dir); err != nil {
			return err
		}
	}
	nativeMCP, err := planOpencodeV2MCPWithAccess(root, src, files)
	if err != nil {
		return err
	}
	provider, err := planOpencodeProviderWithAccess(root, src, files)
	if err != nil {
		return err
	}
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.Commands, src.MCPs, src.Settings); err != nil {
		return err
	}
	rules, err := importOpencodeRules(root, importSourcePath(root, src.Rules), files)
	if err != nil {
		return err
	}
	agents := 0
	for _, dir := range []string{opencodeLegacyAgentsDir, opencodeAgentsDir} {
		n, err := im.importOpencodeAgents(root, dir, importSourcePath(root, src.Agents))
		if err != nil {
			return err
		}
		agents += n
	}
	agents -= sharedMarkdownNames(filepath.Join(root, opencodeLegacyAgentsDir), filepath.Join(root, opencodeAgentsDir))
	skills, err := im.importScopedSkillFoldersWith(root, []string{opencodeSkillsDir, ".agents/skills", ".claude/skills"}, importSourcePath(root, src.Skills), &opencodeSkillFields)
	if err != nil {
		return err
	}
	commands := 0
	for _, dir := range []string{opencodeLegacyCommandsDir, opencodeCommandsDir} {
		n, err := im.importOpencodeMarkdownDir(root, dir, importSourcePath(root, src.Commands))
		if err != nil {
			return err
		}
		commands += n
	}
	commands -= sharedMarkdownNames(filepath.Join(root, opencodeLegacyCommandsDir), filepath.Join(root, opencodeCommandsDir))
	mcps, err := im.importOpencodeMCP(root, importSourcePath(root, src.MCPs))
	if err != nil {
		return err
	}
	settings, err := im.importPortableSettings(root, opencodeMCPFile, importSourcePath(root, src.Settings), portableSettingsShape{target: "opencode"})
	if err != nil {
		return err
	}
	permissions, err := im.importOpencodePermissions(root, importSourcePath(root, src.Settings))
	if err != nil {
		return err
	}
	settings += permissions
	if provider != nil {
		if err := im.writeOpencodeProvider(provider, importSourcePath(root, src.Settings)); err != nil {
			return err
		}
		settings++
	}
	if nativeMCP != nil {
		if err := im.writeOpencodeV2MCP(nativeMCP, importSourcePath(root, src.Settings)); err != nil {
			return err
		}
		settings++
	}
	if _, err := mirrorMainFileWithAccess(root, opencodeMainFile(root), files); err != nil {
		return err
	}
	printImportSummary(importKindCounts{spec.KindRule: rules, spec.KindAgent: agents, spec.KindSkill: skills, spec.KindCommand: commands, spec.KindMCP: mcps, spec.KindSettings: settings}, "")
	noteImportedOnceDuplicates(root, "opencode", importHookConfig)
	return nil
}

func warnOpencodeNestedMarkdown(root, dir string) error {
	src := filepath.Join(root, dir)
	return spec.WalkSourceRoot(src, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && path == src {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		if !d.IsDir() && filepath.Dir(path) != src && filepath.Ext(d.Name()) == ".md" {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			importRunOutput().Keptf("warning: opencode: skipped %s because portable agent and command names cannot contain slashes\n", filepath.ToSlash(rel))
		}
		return nil
	})
}

// importOpencodeRules reconstructs rule specs by slicing OpenCode's
// entry-point file on `## ` headings; OpenCode has no dedicated rules
// directory, and `.opencode/commands/*.md` is a slash-command surface,
// not a rules one.
func importOpencodeRules(root, dstDir string, files projectfs.Access) (int, error) {
	return sliceMirroredMainFileWithAccess(root, opencodeMainFile(root), dstDir, files)
}

// importOpencodeMarkdownDir copies every top-level `*.md` in the named
// OpenCode dir byte-for-byte (header stripped) into dstDir. Covers the
// flat per-file surfaces `.opencode/agents/` (native subagents) and
// `.opencode/commands/` (slash commands).
func (im importer) importOpencodeMarkdownDir(root, dir, dstDir string) (int, error) {
	return im.copyMarkdownDir(filepath.Join(root, dir), dstDir)
}

// importOpencodeAgents copies the `*.md` agents in dir like
// importOpencodeMarkdownDir, with `steps` imported as the portable
// `maxTurns`.
func (im importer) importOpencodeAgents(root, dir, dstDir string) (int, error) {
	src := filepath.Join(root, dir)
	if !dirExists(src) {
		return 0, nil
	}
	return im.importFlatMarkdownFilesAt(src, dstDir, reconciledAllSpecFields, func(data []byte, dst string) ([]byte, error) {
		data, err := im.importPortableAgentKey(nativeAgentMarkdown(data), dst, "opencode", "steps", "maxTurns", false)
		if err != nil {
			return nil, err
		}
		for _, key := range []string{"permissions", "request", "system", "disabled"} {
			data, err = importScopedAgentValue(data, "opencode", key, key, key, nil, nil)
			if err != nil {
				return nil, err
			}
		}
		data, err = im.importOpencodeAgentMode(data, dst)
		if err != nil {
			return nil, err
		}
		return im.importScopedTargetKeys(data, dst, "opencode")
	})
}

// importOpencodeMCP reads `opencode.json` and writes one yaml per
// `mcp.<name>` entry. The OpenCode shape differs from the standard
// `mcpServers` schema: entries carry `type: "local"|"remote"`, `command`
// is an array (`["cmd", "arg1", "arg2"]`), and env vars live under
// `environment`. This translator normalizes each entry into the
// agnostic MCP shape (`command:` string + `args:` slice, `env:` map)
// before writing so the YAML re-emits cleanly.
func importOpencodeMCP(root, dstDir string) (int, error) {
	return importer{}.importOpencodeMCP(root, dstDir)
}

func (im importer) importOpencodeMCP(root, dstDir string) (int, error) {
	_, native, err := im.readOpencodeMCP(root)
	if err != nil || native {
		return 0, err
	}
	servers, err := im.readJSONCMapAt(filepath.Join(root, opencodeMCPFile), opencodeMCPKey)
	if err != nil || len(servers) == 0 {
		return 0, err
	}
	normalized := map[string]any{}
	for name, raw := range servers {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		normalized[name] = opencodeMCPSpec(entry)
	}
	return im.writeMCPYAMLs("opencode", normalized, dstDir)
}

// opencodeMCPSpec maps one `mcp.<name>` entry to spec meta. An explicit
// `enabled: true` stays, under `x-opencode`, so sync writes the entry
// back as it was.
func opencodeMCPSpec(entry map[string]any) map[string]any {
	spec := normalizeOpencodeMCPEntry(entry)
	if entry["enabled"] == true {
		spec["enabled"] = true
	}
	return nestOpencodeOnlyMCPKeys(spec)
}

// opencodePortableMCPKeys are the spec keys the OpenCode adapter reads
// at the top level of an MCP spec (buildMCPEntry).
var opencodePortableMCPKeys = []string{"command", "args", "env", "cwd", "url", "headers", "disabled", "timeout"}

// nestOpencodeOnlyMCPKeys moves every key sync would not read at the top
// level, such as `oauth: false`, under `x-opencode`, which sync writes
// back to the server entry. The spec writer still leaves out a server
// whose `x-opencode` holds a credential.
func nestOpencodeOnlyMCPKeys(entry map[string]any) map[string]any {
	native := map[string]any{}
	for k, v := range entry {
		if !slices.Contains(opencodePortableMCPKeys, k) {
			native[k] = v
			delete(entry, k)
		}
	}
	if len(native) > 0 {
		entry["x-opencode"] = native
	}
	return entry
}

// normalizeOpencodeMCPEntry maps OpenCode's MCP entry shape to the
// agnostic spec shape: drop `type`, split `command: [cmd, args...]`
// into `command` + `args`, rename `environment` → `env`, and invert
// `enabled: false` to the spec's own `disabled: true` (#555). Other
// keys (url, headers, ...) pass through unchanged so HTTP/remote
// entries survive a round-trip.
func normalizeOpencodeMCPEntry(entry map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range entry {
		switch k {
		case "type":
			continue
		case "environment":
			out["env"] = v
		case "command":
			cmd, args := splitOpencodeCommand(v)
			if cmd != "" {
				out["command"] = cmd
			}
			if len(args) > 0 {
				out["args"] = args
			}
		case "enabled":
			if enabled, ok := v.(bool); ok && !enabled {
				out["disabled"] = true
			}
		default:
			out[k] = v
		}
	}
	return out
}

// splitOpencodeCommand interprets v as a JSON-decoded array of strings
// (`["cmd", "arg1", ...]`) and returns the first element as the
// command and the rest as args. A plain string value falls back to
// command-only.
func splitOpencodeCommand(v any) (string, []string) {
	if s, ok := v.(string); ok {
		return s, nil
	}
	list, ok := v.([]any)
	if !ok || len(list) == 0 {
		return "", nil
	}
	cmd, _ := list[0].(string)
	args := make([]string, 0, len(list)-1)
	for _, x := range list[1:] {
		if s, ok := x.(string); ok {
			args = append(args, s)
		}
	}
	return cmd, args
}

func opencodeMCPEnvReference(target, field, value string) bool {
	if target != "opencode" || !strings.HasPrefix(strings.TrimPrefix(field, "."), "x-opencode.") {
		return false
	}
	refs := opencodeReference.FindAllString(value, -1)
	if len(refs) == 0 {
		return false
	}
	for _, ref := range refs {
		if !strings.HasPrefix(ref, "{env:") {
			return false
		}
	}
	return strings.TrimSpace(opencodeReference.ReplaceAllString(value, "")) == ""
}

// sharedMarkdownNames counts the top-level `*.md` names both folders
// hold, which import writes to one spec.
func sharedMarkdownNames(a, b string) int {
	entries, err := os.ReadDir(a)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") && fileExists(filepath.Join(b, e.Name())) {
			n++
		}
	}
	return n
}
