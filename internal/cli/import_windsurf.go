package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// windsurfRulesDirs lists the rules directories Devin Desktop (the
// renamed Windsurf) reads, preferred first. Import walks the first one
// that exists so both pre- and post-rename projects round-trip.
var windsurfRulesDirs = []string{
	filepath.Join(".devin", "rules"),
	filepath.Join(".windsurf", "rules"),
}

// windsurfSkillsDirs lists every documented project skill path in
// precedence order. The shared Agent Skills path comes first, followed by
// Devin's own current path and the Windsurf compatibility path.
var windsurfSkillsDirs = []string{
	filepath.Join(".agents", "skills"),
	filepath.Join(".devin", "skills"),
	filepath.Join(".windsurf", "skills"),
}

// windsurfAgentsDir is Devin CLI's native custom-subagent directory
// (docs.devin.ai/cli/subagents): flat `<name>.md` files, not the
// pre-#638 `agent-<name>.md` rule-form.
const windsurfAgentsDir = ".devin/agents"

// windsurfMCPFile is the project-scoped MCP server registry Devin
// Local reads (docs.devin.ai/cli/extensibility/mcp/configuration).
const windsurfMCPFile = ".devin/mcp_config.json"

// windsurfMCPKey is the top-level JSON object holding the server map.
const windsurfMCPKey = "mcpServers"

// windsurfHooksFile is Devin CLI's project-scoped hooks file
// (docs.devin.ai/cli/extensibility/hooks/overview, #629).
const windsurfHooksFile = ".devin/hooks.v1.json"

// windsurfOwnOutputSubtrees are the root-relative directories the
// windsurf adapter's own emit writes as always-unscoped output: the
// preferred and legacy rules dirs, the native agents dir, and every
// path windsurfSkillsDirs reads (windsurf.go's defaultDir/legacyDir/
// defaultAgentsDir/defaultSkillsDir, duplicated here since adapter
// constants are unexported the same way antigravityOwnOutputSubtrees
// already duplicates antigravity's). These are pruned by exact
// root-relative path so import does not misread the tool's own
// rules/agents/skills tree as a nested scope, matching
// antigravityOwnOutputSubtrees (#1123).
var windsurfOwnOutputSubtrees = map[string]bool{
	".devin/rules":     true,
	".devin/agents":    true,
	".devin/skills":    true,
	".windsurf/rules":  true,
	".windsurf/skills": true,
	".agents/skills":   true,
}

// windsurfRulesDirFromCfg returns the project-relative
// `outputs.windsurf.rules-dir` path when configured, otherwise "".
func windsurfRulesDirFromCfg(cfg *config.Config) string {
	return rulesDirFromCfg(cfg, "windsurf")
}

// windsurfImportDir returns `outputs.windsurf.rules-dir` verbatim when
// configured, the same path emission itself resolves to
// (emit.OutputRulesDir), so a synced custom directory round-trips
// instead of import falling back to disk detection and finding nothing
// at either conventional default (#1123). Unconfigured, it returns the
// first existing candidate among windsurfRulesDirs, defaulting to the
// preferred `.devin/rules` when neither exists yet.
func windsurfImportDir(root string, cfg *config.Config) string {
	if dir := windsurfRulesDirFromCfg(cfg); dir != "" {
		return dir
	}
	for _, d := range windsurfRulesDirs {
		if projectfs.DirExists(filepath.Join(root, d)) {
			return d
		}
	}
	return windsurfRulesDirs[0]
}

// windsurfScopedRulesDirs returns every project sub-directory holding
// its own copy of rulesDir, sorted, root excluded. Devin reads
// "`.devin/rules` or `.windsurf/rules` in any sub-directory of your
// workspace" (docs.devin.ai/desktop/cascade/memories), which is where
// sync writes a scoped rule, so import has to look there too.
// `CheckScopePath` rejects nothing about a name like `.github` or
// `vendor`, so emission accepts a scope there and import must be able
// to round-trip it: pruning every hidden directory and a hardcoded
// `vendor` list, the way an earlier
// draft of this function did, silently orphaned
// `.github/.devin/rules/release.md` on the next full sync (#1123,
// mirroring antigravityScopedRulesDirs's own earlier draft, #1114).
// Pruning matches the exact root-relative path, never a bare directory
// name at any depth either: an earlier draft skipped every directory
// named after a source root's first segment, so `sources.rules:
// config/rules` pruned `packages/api/config` too, and a legitimate
// `packages/api/config/.devin/rules/auth.md` scope never imported
// (#1123). Only `.git`, agnostic-ai's own configured source
// directories, windsurfOwnOutputSubtrees, and what importTree leaves
// out (every `node_modules` among it) are pruned now; see
// scopedRulesDirs, the walker this and antigravityScopedRulesDirs
// share.
func (im importer) windsurfScopedRulesDirs(root, rulesDir string, src config.Sources) ([]string, error) {
	return im.scopedRulesDirs(root, rulesDir, windsurfOwnOutputSubtrees, src)
}

// normalizeWindsurfRuleMeta turns Devin's `trigger` activation key back
// into the generic `alwaysApply` the spec format uses, so a synced rule
// imports to the spec it came from. `always_on` is the mode a bare file
// already has; the other three all mean "not always on", and the
// `globs` / `description` keys sitting next to the trigger carry which
// one it was (docs.devin.ai/cli/extensibility/rules). An unrecognized
// value is left alone rather than guessed at.
func normalizeWindsurfRuleMeta(meta map[string]any) {
	trigger, ok := meta["trigger"].(string)
	if !ok {
		return
	}
	switch trigger {
	case "always_on":
		delete(meta, "trigger")
		meta["alwaysApply"] = true
	case "glob", "model_decision", "manual":
		delete(meta, "trigger")
		meta["alwaysApply"] = false
	}
}

// normalizeWindsurfSkill turns `triggers: [user]`, the form sync writes
// for `disable-model-invocation: true`, back into that portable field,
// and moves any other trigger policy under the target namespace. The
// skill renderer resolves it back to top-level `triggers` for Windsurf
// without leaking that native key to other targets.
func normalizeWindsurfSkill(data []byte) ([]byte, error) {
	meta, body := textedit.SplitMdcFrontmatter(data)
	triggers, ok := meta["triggers"]
	if !ok {
		return data, nil
	}
	delete(meta, "triggers")
	if list, _ := triggers.([]any); len(list) == 1 && list[0] == "user" && meta["disable-model-invocation"] == nil {
		meta["disable-model-invocation"] = true
		return skillMarkdownOf(meta, body)
	}
	targetMeta, _ := meta["x-windsurf"].(map[string]any)
	if targetMeta == nil {
		targetMeta = map[string]any{}
	}
	targetMeta["triggers"] = triggers
	meta["x-windsurf"] = targetMeta
	return skillMarkdownOf(meta, body)
}

// skillMarkdownOf renders an imported SKILL.md from its frontmatter and
// body.
func skillMarkdownOf(meta map[string]any, body string) ([]byte, error) {
	front, err := yaml.Marshal(meta)
	if err != nil {
		return nil, fmt.Errorf("marshal frontmatter: %w", err)
	}
	out := "---\n" + string(front) + "---\n"
	if body != "" {
		out += "\n" + body
		if !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
	}
	return []byte(out), nil
}

// importFromWindsurf reads an existing Devin Desktop / Windsurf project
// and writes specs into the configured source directories, reversing
// the windsurf emit:
//
//   - `.devin/rules/*.md` (or the legacy `.windsurf/rules/*.md`)
//     reclassifies by filename prefix into rules and agents
//     (`agent-<name>.md`); a `skill-<name>.md` there still imports as a
//     skill too, covering projects synced before skills moved to a
//     native folder. The `trigger` activation key translates back into
//     `alwaysApply` / `globs` / `description` via
//     normalizeWindsurfRuleMeta. The rules directory itself is
//     `outputs.windsurf.rules-dir` when configured, the same path
//     emission writes to, and only falls back to disk detection between
//     the two conventional defaults when unconfigured (#1123).
//   - `<scope>/.devin/rules/*.md` in any project sub-directory imports
//     back to a scoped spec at `rules/<scope>/<name>.md`, the emit side
//     of #628, scanning the whole project tree rather than a fixed list
//     of candidate directories so a scope named `.github`, `vendor`, or
//     anything else `CheckScopePath` accepts still round-trips (#1123).
//   - `.devin/agents/*.md` (the native subagent directory) reconstructs
//     agents, minus the provenance header. `model` and any `x-windsurf` key
//     round-trip untouched, and `max-nesting` moves under `x-windsurf`. One
//     list becomes can only when every native name has an exact neutral form.
//   - `.agents/skills/`, `.devin/skills/`, and `.windsurf/skills/`
//     reconstruct native skill folders with bundled assets. Earlier paths
//     win same-name collisions. `triggers: [user]` imports as
//     `disable-model-invocation: true`; any other `triggers` moves under
//     `x-windsurf`, so the invocation boundary survives sync without leaking.
//   - `.devin/mcp_config.json`'s `mcpServers` map writes one yaml per
//     server. See importWindsurfMCP for the `transport` -> `type`
//     rename this importer applies on the way in.
//   - `.devin/hooks.v1.json` writes one yaml per matcher group, same
//     collapsing rule as importClaudeHooks. Unlike that file, there is
//     no `"hooks"` wrapper key to unwrap, and a `type: prompt` entry
//     imports with `prompt:` in place of `command:` (#629).
//   - a hand-authored `.devinignore` reconstructs an ignore spec (#754),
//     falling back to `.windsurfignore`, the second file sync writes
//     from the same spec, when `.devinignore` is absent (#863).
func importFromWindsurf(root string, src config.Sources, cfg *config.Config) error {
	return importer{}.importFromWindsurf(root, src, cfg)
}

func (im importer) importFromWindsurf(root string, src config.Sources, cfg *config.Config) error {
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.Hooks, src.MCPs, src.Settings); err != nil {
		return err
	}
	rulesDir := windsurfImportDir(root, cfg)
	// Scoped discovery runs before any import write below: a genuine
	// scopedRulesDirs failure (the project root itself unreadable, not
	// a stray directory elsewhere in the tree, which the walker now
	// warns about and skips past on its own) then aborts with nothing
	// imported yet, rather than leaving the root-level rules already
	// written and everything else missing (#1124 review).
	scopes, err := im.windsurfScopedRulesDirs(root, rulesDir, src)
	if err != nil {
		return err
	}
	// Discovery only Stats each candidate rules dir; preflight actually
	// reads every one of them, root included, before any is imported,
	// so a directory that exists but cannot be read (projectfs.DirExists passed,
	// the real read fails) aborts before the root import can overwrite
	// its destination out from under a scoped import that then fails
	// (#1124 review).
	if err := im.preflightRulesDirs(root, rulesDir, scopes); err != nil {
		return err
	}
	c, err := im.importRulesDirectoryWith(root, rulesDir, src, rulesDirImportOpts{
		NormalizeMeta: normalizeWindsurfRuleMeta,
	})
	if err != nil {
		return err
	}
	for _, scope := range scopes {
		scoped, err := im.importRulesDirectoryWith(root, filepath.Join(scope, rulesDir), src, rulesDirImportOpts{
			ScopePrefix:   scope,
			NormalizeMeta: normalizeWindsurfRuleMeta,
			NativeTarget:  "windsurf",
			NativeKeys:    []string{"globs"},
		})
		if err != nil {
			return err
		}
		c.add(scoped)
	}
	nativeAgents, err := im.importFlatMarkdownFilesWith(filepath.Join(root, windsurfAgentsDir), im.importSourcePath(root, src.Agents), windsurfAgentFields, func(data []byte) ([]byte, error) {
		data, err := importNativeAgentTools(data, "windsurf", "allowed-tools")
		if err != nil {
			return nil, err
		}
		return importNativeAgentFields(data, "windsurf", "max-nesting")
	})
	if err != nil {
		return err
	}
	c.agents += nativeAgents
	seenSkills := map[string]bool{}
	skillsDirs := windsurfSkillsDirs
	if cfg != nil && cfg.Outputs["windsurf"].SkillsDir != "" {
		skillsDirs = []string{cfg.Outputs["windsurf"].SkillsDir}
	}
	writers := adapters.SkillDirectoryWriters(cfg)
	for _, skillsDir := range skillsDirs {
		dedicated := cfg != nil
		for _, writer := range writers[filepath.Clean(skillsDir)] {
			if writer != "windsurf" {
				dedicated = false
			}
		}
		fields := windsurfSkillFields
		if dedicated {
			fields.preserve = preserveDedicatedWindsurfSkillPolicy
		}
		folderSkills, err := im.importSkillFoldersWith(root, filepath.Join(root, skillsDir), im.importSourcePath(root, src.Skills), skillFolderImportOpts{
			SkipNames:      seenSkills,
			TransformSkill: normalizeWindsurfSkill,
			Fields:         &fields,
		})
		if err != nil {
			return err
		}
		c.skills += folderSkills
	}
	mcps, err := im.importWindsurfMCP(root, im.importSourcePath(root, src.MCPs))
	if err != nil {
		return err
	}
	hooks, err := im.importWindsurfHooks(root, im.importSourcePath(root, src.Hooks))
	if err != nil {
		return err
	}
	ignores, err := im.importIgnoreFile(root, "windsurf", src)
	if err != nil {
		return err
	}
	settings, err := im.importWindsurfPermissions(root, im.importSourcePath(root, src.Settings), importSyncRoots(root))
	if err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindRule: c.rules, spec.KindAgent: c.agents, spec.KindSkill: c.skills, spec.KindHook: hooks, spec.KindMCP: mcps, spec.KindIgnore: ignores, spec.KindSettings: settings}, "")
	return im.noteWindsurfLegacyRules(root, scopes, cfg)
}

// noteWindsurfLegacyRules tells the user to delete each hand-written rule
// in the legacy `.windsurf/rules/`, on every import while it stays. Sync writes the same
// rule to `.devin/rules/`, Devin loads both folders, and sync leaves a
// file it did not write in place, so every rule would load twice. Import
// never removes a file it did not write.
func (im importer) noteWindsurfLegacyRules(root string, scopes []string, cfg *config.Config) error {
	if cfg == nil || !slices.Contains(cfg.Targets, "windsurf") || windsurfRulesDirFromCfg(cfg) != "" {
		return nil
	}
	for _, scope := range append([]string{""}, scopes...) {
		dir, dest := filepath.Join(scope, windsurfRulesDirs[1]), filepath.Join(scope, windsurfRulesDirs[0])
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() && isPackagesDir(d.Name()) {
				return filepath.SkipDir
			}
			if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
				return err
			}
			data, err := im.readRegular(path)
			if err != nil {
				return fmt.Errorf("read %s: %w", path, err)
			}
			if header.Has(string(data)) {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return fmt.Errorf("resolve %s: %w", path, err)
			}
			im.output().Summaryf("  ! delete %s after the next sync: sync writes it to %s, and Devin loads both folders\n",
				filepath.ToSlash(rel), filepath.ToSlash(dest)+"/")
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// importWindsurfMCP reads `.devin/mcp_config.json` and writes one yaml
// per `mcpServers.<name>` entry into dstDir. Devin's own file spells
// the transport discriminant `transport`, not the `type` key
// agnostic-ai's spec meta uses everywhere else (see the windsurf
// adapter's mcp.go), so this renames it on the way in. A url-only
// entry with no explicit `transport` (Devin's own default) still
// infers `type: http` via writeMCPYAMLs, the same way every other
// JSON-map importer does. No-op when the file is absent.
func importWindsurfMCP(root, dstDir string) (int, error) {
	return importer{}.importWindsurfMCP(root, dstDir)
}

func (im importer) importWindsurfMCP(root, dstDir string) (int, error) {
	servers, err := im.readJSONMapAt(filepath.Join(root, windsurfMCPFile), windsurfMCPKey)
	if err != nil || len(servers) == 0 {
		return 0, err
	}
	for _, raw := range servers {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		normalizeWindsurfMCPEntry(entry)
	}
	return im.writeMCPYAMLs("windsurf", servers, dstDir)
}

func normalizeWindsurfMCPEntry(entry map[string]any) {
	if transport, ok := entry["transport"]; ok {
		entry["type"] = transport
		delete(entry, "transport")
	}
}
