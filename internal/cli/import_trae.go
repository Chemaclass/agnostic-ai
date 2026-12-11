package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/adapters/trae"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

const (
	// traeRulesDir is where Trae reads always-on rules and agents
	// (reclassified by filename prefix; see classifyRulesDirFile).
	traeRulesDir = ".trae/rules"
	// traeAgentsDir is Trae's native project-subagent path
	// (docs.trae.ai/ide/subagents): flat `<name>.md` files, not the
	// pre-#638 `agent-<name>.md` rule-form.
	traeAgentsDir = ".trae/agents"
	// traeSkillsDir is Trae's native skills path
	// (docs.trae.ai/ide/skills): a folder per skill holding a SKILL.md,
	// the layout `sync` writes today.
	traeSkillsDir = ".trae/skills"
	// traeCommandsDir is where Trae reads custom commands: one markdown
	// file per command, `name` + `description` frontmatter and the body
	// as the prompt.
	traeCommandsDir = ".trae/commands"
	// traeMCPFile is the project-root MCP server registry Trae reads
	// (docs.trae.ai/ide/add-mcp-servers).
	traeMCPFile = ".trae/mcp.json"
	// traeMCPKey is the top-level JSON object holding the server map.
	traeMCPKey = "mcpServers"
)

// importFromTrae reads an existing Trae project and writes specs into
// the configured source directories, reversing the trae emit:
//
//   - `.trae/rules/*.md` reclassifies by filename prefix into rules and
//     agents (`agent-<name>.md`); a `skill-<name>.md` there still
//     imports as a skill too, and an `agent-<name>.md` covers projects
//     synced before agents moved to their own directory (#638).
//   - `.trae/agents/*.md` (the native subagent directory) reconstructs
//     agents, byte-for-byte minus the provenance header, so `model`,
//     `tools`, and any `x-trae` key round-trip untouched. The generic
//     spec spells `tools` as a list and Trae as a comma-separated
//     string, so that one field re-imports in Trae's spelling.
//   - `.trae/skills/` then `.agents/skills/` reconstruct skills with
//     bundled assets. Trae's own folder wins for duplicate names.
//   - commands up to three directories below `.trae/commands/` keep their native paths.
//   - `.trae/hooks.json` reconstructs one hook spec per matcher group,
//     carrying Trae's group-level `loop_limit`. See
//     import_trae_hooks.go.
//   - a hand-authored `.trae/.ignore` reconstructs an ignore spec (#754).
//   - `.trae/mcp.json`'s `mcpServers` map writes one yaml per server.
//     Trae's schema has no `type` key, so a `url`-only entry infers
//     `type: http` on the way in (see importJSONMCPMap) the same way a
//     freshly emitted file would round-trip.
func (im importer) importFromTrae(root string, src config.Sources) error {
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.Commands, src.Hooks, src.MCPs); err != nil {
		return err
	}
	scopes, err := im.scopedRulesDirs(root, traeRulesDir, map[string]bool{".trae": true}, src)
	if err != nil {
		return err
	}
	if err := im.preflightRulesDirs(root, traeRulesDir, scopes); err != nil {
		return err
	}
	seenRules := map[string]importedRuleContent{}
	c, err := im.importRulesDirectoryWith(root, traeRulesDir, src, rulesDirImportOpts{Seen: seenRules})
	if err != nil {
		return err
	}
	for _, scope := range scopes {
		scoped, err := im.importRulesDirectoryWith(root, filepath.Join(scope, traeRulesDir), src, rulesDirImportOpts{
			ScopePrefix: scope,
			Seen:        seenRules,
		})
		if err != nil {
			return err
		}
		c.add(scoped)
	}
	nativeAgents, err := im.importFlatMarkdownFiles(filepath.Join(root, traeAgentsDir), im.importSourcePath(root, src.Agents), traeAgentFields)
	if err != nil {
		return err
	}
	c.agents += nativeAgents
	seenSkills := map[string]bool{}
	for _, dir := range []string{traeSkillsDir, ".agents/skills"} {
		folderSkills, err := im.importSkillFoldersWith(root, filepath.Join(root, dir), im.importSourcePath(root, src.Skills), skillFolderImportOpts{SkipNames: seenSkills, ReserveSourceNames: dir == traeSkillsDir})
		if err != nil {
			return err
		}
		c.skills += folderSkills
	}
	commands, err := im.importTraeCommands(root, im.importSourcePath(root, src.Commands))
	if err != nil {
		return err
	}
	hooks, err := im.importTraeHooks(root, im.importSourcePath(root, src.Hooks))
	if err != nil {
		return err
	}
	mcps, err := im.importTraeMCP(root, im.importSourcePath(root, src.MCPs))
	if err != nil {
		return err
	}
	ignores, err := im.importIgnoreFile(root, "trae", src)
	if err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindRule: c.rules, spec.KindAgent: c.agents, spec.KindSkill: c.skills, spec.KindCommand: commands, spec.KindHook: hooks, spec.KindMCP: mcps, spec.KindIgnore: ignores}, "")
	return nil
}

func (im importer) importTraeCommands(root, dstDir string) (int, error) {
	srcDir := filepath.Join(root, traeCommandsDir)
	if !im.dirExists(srcDir) || im.skippedByImportAll(im.importAllRoot(), srcDir, true) {
		return 0, nil
	}
	type nestedCommand struct {
		source, relative string
		content          []byte
	}
	var commands []nestedCommand
	seen := map[string]string{}
	walk := filepath.WalkDir
	if dirInsideWithAccess(root, srcDir, im.files) {
		walk = spec.WalkSourceRoot
	}
	err := walk(srcDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if path == srcDir && errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("read %s: %w", path, walkErr)
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return fmt.Errorf("resolve command %s: %w", path, err)
		}
		if path != srcDir && leftOutOfImport(entry.Name(), entry.IsDir()) {
			return skipLeftOut(entry.IsDir())
		}
		if entry.IsDir() {
			if strings.Count(filepath.ToSlash(rel), "/") >= trae.MaxCommandSubdirectories {
				return fs.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".md" || im.skippedByImportAll(im.importAllRoot(), path, false) {
			return nil
		}
		if !projectfs.RegularFileInsideWithAccess(root, path, im.files) {
			return fmt.Errorf("%s: command must be a regular file inside the project", path)
		}
		data, err := im.readRegular(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		data = repairLooseFrontmatter([]byte(header.Strip(string(data))))
		meta, body := textedit.SplitMdcFrontmatter(data)
		name, _ := meta["name"].(string)
		if name == "" {
			name = strings.TrimSuffix(entry.Name(), ".md")
		}
		key := strings.ToLower(name)
		if prior, exists := seen[key]; exists {
			return fmt.Errorf("%s: command %q also appears in %s", path, name, prior)
		}
		seen[key] = path
		if filepath.Dir(rel) == "." {
			return nil
		}
		native, _ := meta["x-trae"].(map[string]any)
		if native == nil {
			native = map[string]any{}
		}
		native[trae.CommandPathKey] = filepath.ToSlash(rel)
		meta["x-trae"] = native
		meta["name"] = name
		content, err := writeFrontmatter(meta, body)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		commands = append(commands, nestedCommand{source: path, relative: rel, content: content})
		return nil
	})
	if err != nil {
		return 0, err
	}
	count, err := im.copyMarkdownDir(srcDir, dstDir)
	if err != nil {
		return count, err
	}
	for _, command := range commands {
		importReadingNative(command.source)
		out := filepath.Join(dstDir, command.relative)
		if err := im.importMkdirAll(filepath.Dir(out)); err != nil {
			return count, fmt.Errorf("mkdir %s: %w", filepath.Dir(out), err)
		}
		if err := im.importWriteSpecMarkdown(out, command.content, 0o644, fieldsOf("name", "description", "x-trae")); err != nil {
			return count, fmt.Errorf("write %s: %w", out, err)
		}
		count++
	}
	return count, nil
}

// importTraeMCP reads `.trae/mcp.json` and writes one yaml per
// `mcpServers.<name>` entry into dstDir. No-op when the file is absent.
func (im importer) importTraeMCP(root, dstDir string) (int, error) {
	return im.importJSONMCPMap("trae", filepath.Join(root, traeMCPFile), traeMCPKey, dstDir)
}
