package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// antigravityRulesDirs lists the rules directories Antigravity reads,
// preferred first: "Antigravity defaults to `.agents/rules`, but still
// maintains backward compatibility for `.agent/rules`"
// (antigravity.google/docs/rules-workflows?tab=ide). Import walks the
// first one that exists so both pre- and post-plural-default projects
// round-trip.
var antigravityRulesDirs = []string{
	filepath.Join(".agents", "rules"),
	filepath.Join(".agent", "rules"),
}

// antigravityMainFiles lists the project-instructions entry-point file
// Antigravity discovers in a subdirectory, preferred first:
// "<dir>/.agents/AGENTS.md or <dir>/.agents/GEMINI.md"
// (antigravity.google/docs/rules). Import walks the first one that
// exists so both post-#1114 and pre-#1114 projects round-trip; the
// singular `.agent/AGENTS.md` predates the documented path.
var antigravityMainFiles = []string{
	filepath.Join(".agents", "AGENTS.md"),
	filepath.Join(".agent", "AGENTS.md"),
}

// antigravityDefaultAgentsDir is Antigravity's native custom-subagent
// root. New output uses `<name>/agent.md`; import falls back to the
// older flat `<name>.md` form when no nested profiles exist.
const antigravityDefaultAgentsDir = ".agents/agents"

// antigravityMCPFile mirrors the antigravity adapter's own
// defaultMCPFile (internal/adapters/antigravity/antigravity.go).
// Adapter packages cannot import each other, so the literal path is
// duplicated the way every other target's importer already does.
const antigravityMCPFile = ".agents/mcp_config.json"

const antigravityMCPKey = "mcpServers"

// antigravityMCPTopLevel are the mcp_config.json server keys captured
// as first-class MCP spec fields: stdio's `command`/`args`/`env`/`cwd`,
// remote's `headers`, and the shared `disabled` flag
// (antigravity.google/docs/mcp?tab=ide). `serverUrl` is also a known field
// but renames to the spec's generic `url` before writing, since
// buildMCPServer reads the spec's `url` and emits `serverUrl`. Antigravity
// also accepts `url` as an alias, but not `httpUrl`. Any other documented
// field (`authProviderType`, `oauth`, `disabledTools`, same page) or any
// field the vendor adds next is
// preserved under `x-antigravity` instead of dropped, the read side of
// the emit.MergeCustomTargetMeta passthrough mcp.go's buildMCPServer
// writes on the way out, so a sync -> import -> sync cycle converges in
// both directions (#588, #589).
var antigravityMCPTopLevel = map[string]bool{
	"command": true, "args": true, "env": true, "cwd": true,
	"headers": true, "disabled": true,
}

// antigravityImportDir returns `outputs.antigravity.rules-dir` verbatim
// when configured, the same path emission itself resolves to
// (emit.OutputRulesDir), so a synced custom directory round-trips
// instead of import falling back to disk detection and finding nothing
// at either conventional default. Unconfigured, it returns the first
// existing candidate among the conventional default and legacy paths,
// defaulting to the preferred `.agents/rules` when neither exists yet.
func (im importer) antigravityImportDir(root string, cfg *config.Config) string {
	if dir := antigravityRulesDirFromCfg(cfg); dir != "" {
		return dir
	}
	for _, d := range antigravityRulesDirs {
		if im.dirExists(filepath.Join(root, d)) {
			return d
		}
	}
	return antigravityRulesDirs[0]
}

// antigravityRulesDirFromCfg returns the project-relative
// `outputs.antigravity.rules-dir` path when configured, otherwise "".
func antigravityRulesDirFromCfg(cfg *config.Config) string {
	return rulesDirFromCfg(cfg, "antigravity")
}

// antigravityImportMainFile returns the first existing candidate
// entry-point file under root, defaulting to the preferred
// `.agents/AGENTS.md` when neither exists yet.
func antigravityImportMainFile(root string) string {
	for _, f := range antigravityMainFiles {
		if projectfs.FileExists(filepath.Join(root, f)) {
			return f
		}
	}
	return antigravityMainFiles[0]
}

// antigravityOwnOutputSubtrees are the root-relative directories
// Antigravity's own adapter writes as always-unscoped output: the
// plural default and, where one exists, the legacy singular form
// (antigravity.go's defaultRulesDir/defaultSkillsDir/defaultAgentsDir/
// legacyRulesDir/legacySkillsDir, duplicated here since adapter
// constants are unexported the same way antigravityMCPFile already
// duplicates defaultMCPFile). `.agents/plugins` is included too: the
// vendor reserves that path for plugin manifests
// (antigravity.google/docs/plugins) even though agnostic-ai only
// writes under it when a per-kind output key is pointed there
// explicitly. These are pruned by exact root-relative path so import
// does not misread the tool's own rules/skills/agents/plugins tree as
// a nested scope, but `.agents` and `.agent` themselves are not in
// this set: a project can legitimately scope a rule to a directory
// that shares one of those two names, or nest a scope inside one of
// them (`.agents/pkg/.agents/rules/<name>.md`), and pruning either
// root outright, the way an earlier draft did, missed both (#1114
// review).
var antigravityOwnOutputSubtrees = map[string]bool{
	".agents/rules":   true,
	".agents/skills":  true,
	".agents/agents":  true,
	".agents/plugins": true,
	".agent/rules":    true,
	".agent/skills":   true,
}

// antigravityScopedRulesDirs returns every project sub-directory
// holding its own copy of rulesDir, sorted, root excluded. Antigravity
// reads "a `.agents/rules/` directory ... in any subdirectory of your
// project" (antigravity.google/docs/rules), which is where sync writes
// a scoped rule, so import has to look there too. `CheckScopePath`
// rejects nothing about a name like `.github` or `vendor`, so emission
// accepts a scope there and import must be able to round-trip it:
// pruning by a hidden-dir prefix or a
// hardcoded name list, the way an earlier draft of this function (and
// of windsurfScopedRulesDirs, fixed the same way in #1123) did, silently
// orphaned `.github/.agents/rules/release.md` on the next full sync
// (#1114). Only `.git` (never a legitimate scope, and large enough that
// walking it is wasted work), agnostic-ai's own configured source
// directories, antigravityOwnOutputSubtrees, and what importTree leaves
// out (every `node_modules` among it) are pruned; see
// scopedRulesDirs, the walker this and windsurfScopedRulesDirs share.
//
// Pruning matches the exact root-relative path, never a bare directory
// name at any depth: an earlier draft skipped every directory named
// after a source root's first segment, so `sources.rules: config/rules`
// pruned `packages/api/config` too, and a legitimate
// `packages/api/config/.agents/rules/auth.md` scope never imported
// (#1114 review). `.agents` and `.agent` themselves are walked, not
// pruned, for the same reason: an earlier draft special-cased them to
// check-then-skip at the root only, which still missed a scope nested
// one level deeper, `.agents/pkg/.agents/rules/<name>.md` (#1114
// review); walking them like any other directory, and pruning only
// their known output subtrees, finds a scope at any depth underneath.
func (im importer) antigravityScopedRulesDirs(root, rulesDir string, src config.Sources) ([]string, error) {
	return im.scopedRulesDirs(root, rulesDir, antigravityOwnOutputSubtrees, src)
}

// normalizeAntigravityRuleMeta turns Antigravity's `trigger` frontmatter
// key into the generic `alwaysApply` the spec format uses, so a synced
// rule imports to the spec it came from (#1113). The singular `glob`
// spelling the vendor also accepts folds onto the plural `globs` key
// `rulesDirFileContent` reads.
//
// `trigger` itself is never deleted: it stays in meta so the
// `NativeKeys: []string{"trigger"}` passed to importRulesDirectoryWith
// below lifts it, verbatim, into `x-antigravity.trigger`, alongside the
// generic mapping. Collapsing straight to `alwaysApply` and dropping
// the original value lost information the generic fields cannot
// recover alone: a `manual` rule that also carries a `description`
// (the vendor recommends one on every rule) re-derived as
// `model_decision` on the next sync, turning an explicit
// @-mention-only rule into an automatically-loaded one, and an
// unrecognized trigger value re-derived as `always_on`, the most
// active mode (#1117 review). rule.go's ruleTrigger reads the native
// override back and honors it first for exactly that reason.
//
// An unrecognized trigger value gets no generic `alwaysApply` mapping
// and a warning, so it round-trips inert (native override present,
// generic fields silent) rather than silently landing on some default.
func (im importer) normalizeAntigravityRuleMeta(meta map[string]any) {
	if _, hasGlobs := meta["globs"]; !hasGlobs {
		if g, ok := meta["glob"]; ok {
			meta["globs"] = g
		}
	}
	delete(meta, "glob")

	trigger, ok := meta["trigger"].(string)
	if !ok {
		return
	}
	switch trigger {
	case "always_on":
		meta["alwaysApply"] = true
	case "glob", "model_decision", "manual":
		meta["alwaysApply"] = false
	default:
		im.output().Summaryf("  ! antigravity rule trigger %q is not always_on/glob/model_decision/manual; kept verbatim under x-antigravity.trigger\n", trigger)
	}
}

// importFromAntigravity reads an existing Antigravity project under
// root and writes specs into the configured source directories.
//
//   - `.agents/rules/*.md` (or the legacy `.agent/rules/*.md`) walks via
//     the shared rules-directory importer (agent-<name>.md routes to
//     agents, the rest to rules; the provenance header and the leading
//     `# <heading>\n` block are stripped from each body). The rules
//     directory itself is `outputs.antigravity.rules-dir` when
//     configured, the same path emission writes to, and only falls back
//     to disk detection between the two conventional defaults when
//     unconfigured (#1114 review). The
//     `agent-<name>.md` form covers projects synced before agents moved
//     to their own directory (#638). The mandatory `trigger` frontmatter
//     translates back to `alwaysApply` / `globs` / `description` via
//     normalizeAntigravityRuleMeta (#1113) and survives verbatim under
//     `x-antigravity.trigger` too (#1117 review); a pre-#1113 bare rule
//     file carries no frontmatter at all and imports unchanged.
//   - `<scope>/<rules-dir>/*.md` in any project sub-directory imports
//     back to a scoped spec at `rules/<scope>/<name>.md`, the emit side
//     of #1114, with the same `trigger` round-trip the root rules dir
//     gets (#1114 review).
//   - `.agents/agents/<name>/agent.md` (the preferred native subagent form)
//     reconstructs agents, byte-for-byte minus the provenance header,
//     so `model` and any `x-antigravity` key round-trip untouched. A
//     generic `tools` list never reaches the file on emit, so it never
//     comes back from one either. Import falls back to the older flat
//     `.agents/agents/*.md` form only when no nested profile exists, so
//     co-located Goose/OpenHands profiles are not mistaken for
//     Antigravity agents.
//   - When `outputs.antigravity.rules-file` is set in agnostic-ai.yaml,
//     the legacy concatenated file is sliced by H2 sections.
//   - The `mcpServers` map in `outputs.antigravity.mcp-file`, or
//     `.agents/mcp_config.json` when unset, walks via importAntigravityMCP.
//   - `.agents/AGENTS.md` (or the legacy `.agent/AGENTS.md`) mirrors into
//     `.agnostic-ai/AGNOSTIC_AI.md` when present so a hand-edit propagates
//     back into the source body.
func (im importer) importFromAntigravity(root string, src config.Sources, cfg *config.Config) error {
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.MCPs); err != nil {
		return err
	}
	rulesDir := im.antigravityImportDir(root, cfg)
	// Scoped discovery runs before any import write below: a genuine
	// antigravityScopedRulesDirs failure (the project root itself
	// unreadable, not a stray directory elsewhere in the tree, which
	// the walker now warns about and skips past on its own) then
	// aborts with nothing imported yet, rather than leaving the
	// root-level rules already written and everything else missing
	// (#1124 review).
	scopes, err := im.antigravityScopedRulesDirs(root, rulesDir, src)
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
		NormalizeMeta: im.normalizeAntigravityRuleMeta,
		NativeTarget:  "antigravity",
		NativeKeys:    []string{"trigger"},
		FlatOnly:      true,
	})
	if err != nil {
		return err
	}
	for _, scope := range scopes {
		scoped, err := im.importRulesDirectoryWith(root, filepath.Join(scope, rulesDir), src, rulesDirImportOpts{
			ScopePrefix:   scope,
			NormalizeMeta: im.normalizeAntigravityRuleMeta,
			NativeTarget:  "antigravity",
			NativeKeys:    []string{"trigger"},
			FlatOnly:      true,
		})
		if err != nil {
			return err
		}
		c.add(scoped)
	}

	agentsDir := filepath.Join(root, antigravityAgentsDirFromCfg(cfg))
	nativeAgents, err := im.importAntigravityAgents(agentsDir, im.importSourcePath(root, src.Agents))
	if err != nil {
		return err
	}
	c.agents += nativeAgents
	skillsDir := filepath.Join(root, ".agents", "skills")
	if !im.dirExists(skillsDir) {
		skillsDir = filepath.Join(root, ".agent", "skills")
	}
	nativeSkills, err := im.importSkillFolders(root, skillsDir, im.importSourcePath(root, src.Skills))
	if err != nil {
		return err
	}
	c.skills += nativeSkills

	rulesFileCount := 0
	if rulesFile := antigravityRulesFileFromCfg(cfg); rulesFile != "" {
		n, err := im.sliceMainFileByH2(root, rulesFile, im.importSourcePath(root, src.Rules))
		if err != nil {
			return err
		}
		rulesFileCount = n
	}

	mcps, err := im.importAntigravityMCP(root, antigravityMCPFileFromCfg(cfg), im.importSourcePath(root, src.MCPs))
	if err != nil {
		return err
	}

	if _, err := im.mirrorMainFile(root, antigravityImportMainFile(root)); err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindRule: c.rules + rulesFileCount, spec.KindAgent: c.agents, spec.KindSkill: c.skills, spec.KindMCP: mcps}, "")
	return nil
}

// antigravityAgentsDirFromCfg returns the configured native agents root.
func antigravityAgentsDirFromCfg(cfg *config.Config) string {
	if cfg != nil {
		if output, ok := cfg.Outputs["antigravity"]; ok && output.AgentsDir != "" {
			return output.AgentsDir
		}
	}
	return antigravityDefaultAgentsDir
}

// importAntigravityAgents imports the nested profile form first. When
// none exist it accepts the vendor's older flat form for compatibility.
func (im importer) importAntigravityAgents(srcDir, dstDir string) (int, error) {
	entries, err := os.ReadDir(srcDir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", srcDir, err)
	}

	count := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		srcPath := filepath.Join(srcDir, entry.Name(), "agent.md")
		data, err := im.readRegular(srcPath)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return count, fmt.Errorf("read %s: %w", srcPath, err)
		}
		dstPath := filepath.Join(dstDir, entry.Name()+".md")
		moved, err := im.antigravityNativeAgentFields([]byte(header.Strip(string(data))))
		if err != nil {
			return count, fmt.Errorf("read %s: %w", srcPath, err)
		}
		if err := im.importWriteSpecMarkdown(dstPath, moved, 0o644, antigravityAgentFields); err != nil {
			return count, fmt.Errorf("write %s: %w", dstPath, err)
		}
		count++
	}
	if count > 0 {
		return count, nil
	}
	return im.importFlatMarkdownFilesWith(srcDir, dstDir, antigravityAgentFields, im.antigravityNativeAgentFields)
}

// antigravityNativeAgentKeys are the subagent frontmatter keys with no
// shared spec field.
var antigravityNativeAgentKeys = []string{"tools", "commandExecutionPolicy", "mainAgent", "subagent", "mcpServers", "skills", "plugins", "excludeDefaultComponents", "rules", "agents", "hooks"}

// antigravityNativeAgentFields moves the documented subagent keys that
// have no shared spec field under x-antigravity, where sync reads them.
// Inline `mcpServers` can hold credentials, so a server with a literal
// one is left out.
func (im importer) antigravityNativeAgentFields(data []byte) ([]byte, error) {
	moved, err := importNativeAgentFields(data, "antigravity", antigravityNativeAgentKeys...)
	if err != nil {
		return nil, err
	}
	mapping, rest, ok := textedit.FrontmatterNode(moved)
	if !ok {
		return moved, nil
	}
	servers := textedit.MappingValue(textedit.MappingValue(mapping, "x-antigravity"), "mcpServers")
	if servers == nil {
		return moved, nil
	}
	block := textedit.MappingValue(mapping, "x-antigravity")
	clean := im.withoutAntigravityAgentCredentials(servers)
	switch clean {
	case servers:
		return moved, nil
	case nil:
		removeOrShare(block, "mcpServers", nil)
	default:
		setMappingKey(block, "mcpServers", clean)
	}
	return encodeFrontmatter(mapping, rest, "antigravity")
}

// withoutAntigravityAgentCredentials drops each inline server that may
// hold a literal credential: Antigravity has no `${NAME}` reference form
// for an agent's servers, so a rewrite would break a working one. A
// server that cannot be read with confidence (not a mapping, a duplicate
// or non-text key) is left out too. A server with no hit stays as
// written. The list and name-keyed map shapes are both read; a server is
// tracked by position, and its name is only for the warning. It returns
// nil when the field is neither a list nor a map.
func (im importer) withoutAntigravityAgentCredentials(inline *yaml.Node) *yaml.Node {
	out := im.output()
	var nodes []*yaml.Node
	var names []string
	switch inline.Kind {
	case yaml.SequenceNode:
		for i, item := range inline.Content {
			name := fmt.Sprintf("#%d", i+1)
			if v := textedit.MappingValue(item, "name"); v != nil && v.Kind == yaml.ScalarNode && v.Value != "" {
				name = v.Value
			}
			names, nodes = append(names, name), append(nodes, item)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(inline.Content); i += 2 {
			names, nodes = append(names, inline.Content[i].Value), append(nodes, inline.Content[i+1])
		}
	default:
		out.Keptf("%s Antigravity agent mcpServers: left out; the field is neither a list nor a map\n", out.Bang())
		return nil
	}
	var kept []*yaml.Node
	changed := false
	for i, node := range nodes {
		if field := antigravityServerCredential(node); field != "" {
			out.Keptf("%s MCP server %s: left out; %s holds a credential import cannot rewrite\n", out.Bang(), names[i], field)
			changed = true
			continue
		}
		if inline.Kind == yaml.MappingNode {
			kept = append(kept, inline.Content[2*i])
		}
		kept = append(kept, node)
	}
	if !changed {
		return inline
	}
	return &yaml.Node{Kind: inline.Kind, Tag: inline.Tag, Style: inline.Style, Content: kept}
}

// antigravityServerCredential returns the field path of the first thing
// in one inline server that may be a credential, or "". It reads the
// yaml tree, so a number, a non-text key or an unknown key counts like
// any other string: every scalar is checked with its key, and a value of
// only `${NAME}` references passes.
func antigravityServerCredential(node *yaml.Node) string {
	if node.Kind != yaml.MappingNode {
		return "server (not an object)"
	}
	return antigravityNodeCredential(node, "", "")
}

func antigravityNodeCredential(node *yaml.Node, key, path string) string {
	switch node.Kind {
	case yaml.ScalarNode:
		if antigravityLiteralCredential(key, node.Value) {
			return path
		}
	case yaml.MappingNode:
		seen := map[string]bool{}
		for i := 0; i+1 < len(node.Content); i += 2 {
			k := node.Content[i]
			sub := strings.TrimPrefix(path+"."+k.Value, ".")
			if k.Kind != yaml.ScalarNode || seen[k.Value] {
				return sub + " (unreadable key)"
			}
			seen[k.Value] = true
			if field := antigravityNodeCredential(node.Content[i+1], k.Value, sub); field != "" {
				return field
			}
		}
	case yaml.SequenceNode:
		var words []string
		for i, item := range node.Content {
			sub := fmt.Sprintf("%s[%d]", path, i)
			if field := antigravityNodeCredential(item, key, sub); field != "" {
				return field
			}
			if item.Kind == yaml.ScalarNode {
				words = append(words, item.Value)
			}
		}
		if len(words) > 1 && antigravityLiteralCredential(key, strings.Join(words, " ")) {
			return path
		}
	case yaml.AliasNode:
		return path + " (alias)"
	}
	return ""
}

func antigravityLiteralCredential(key, value string) bool {
	if value == "" {
		return false
	}
	if spec.OnlyEnvRefs(value) {
		_, defaulted := spec.StripEnvRefDefaults(value)
		return len(defaulted) > 0
	}
	return credentialSettingValue(key, value) || mcpCredentialUnder(key, value) || preview.CredentialDetected(value)
}

// antigravityRulesFileFromCfg returns the project-relative
// `outputs.antigravity.rules-file` path when configured, otherwise "".
func antigravityRulesFileFromCfg(cfg *config.Config) string {
	if cfg == nil {
		return ""
	}
	if o, ok := cfg.Outputs["antigravity"]; ok {
		return o.RulesFile
	}
	return ""
}

// antigravityMCPFileFromCfg returns `outputs.antigravity.mcp-file` when
// configured, such as a plugin's `.agents/plugins/<name>/mcp.json`,
// otherwise the standalone default.
func antigravityMCPFileFromCfg(cfg *config.Config) string {
	if cfg != nil && cfg.Outputs["antigravity"].MCPFile != "" {
		return cfg.Outputs["antigravity"].MCPFile
	}
	return antigravityMCPFile
}

// importAntigravityMCP reads mcpFile and writes one yaml per
// `mcpServers.<name>` entry into dstDir. No-op when the file is absent
// (#589).
func (im importer) importAntigravityMCP(root, mcpFile, dstDir string) (int, error) {
	mcpPath := mcpFile
	checkRoot := root
	if filepath.IsAbs(mcpPath) {
		var inside bool
		mcpPath, checkRoot, inside = im.importProjectSourcePath(root, mcpPath)
		if !inside {
			return 0, fmt.Errorf("refusing to import MCP file outside the project or inside .git: %s", mcpFile)
		}
	}
	if config.UnsafeProjectPathIn(checkRoot, mcpPath) {
		return 0, fmt.Errorf("refusing to import MCP file outside the project or inside .git: %s", mcpFile)
	}
	servers, err := im.readJSONMapAt(config.ResolveSourcePath(root, mcpPath), antigravityMCPKey)
	if err != nil || len(servers) == 0 {
		return 0, err
	}
	normalized := map[string]any{}
	for name, raw := range servers {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		normalized[name] = normalizeAntigravityMCPEntry(entry)
	}
	return im.writeMCPYAMLs("antigravity", normalized, dstDir)
}

// normalizeAntigravityMCPEntry maps one mcp_config.json server object
// onto the agnostic MCP spec shape (see antigravityMCPTopLevel).
func normalizeAntigravityMCPEntry(entry map[string]any) map[string]any {
	out := map[string]any{}
	xAntigravity := map[string]any{}
	for k, v := range entry {
		switch {
		case k == "serverUrl":
			out["url"] = v
		case antigravityMCPTopLevel[k]:
			out[k] = v
		default:
			xAntigravity[k] = v
		}
	}
	if len(xAntigravity) > 0 {
		out["x-antigravity"] = xAntigravity
	}
	return out
}
