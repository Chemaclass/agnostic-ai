package cli

import (
	"io/fs"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

func captureHelperFiles(root, tool string, exclude ...string) ([]string, error) {
	return newCLIImporter(defaultOutput()).captureHelperFiles(root, tool, exclude...)
}

func captureHookScripts(root, tool string) error {
	return newCLIImporter(defaultOutput()).captureHookScripts(root, tool)
}

func excludeClaudeCredentials(doc *adapters.OrderedJSON) error {
	return newCLIImporter(defaultOutput()).excludeClaudeCredentials(doc)
}

func flatSkillPaths(dir, scope string) map[string]string {
	return newCLIImporter(defaultOutput()).flatSkillPaths(dir, scope)
}

func flushKeptNote(path string, data []byte) {
	newCLIImporter(defaultOutput()).flushKeptNote(path, data)
}

func gooseSettingsLayers(root string) []goosePluginSettings {
	return newCLIImporter(defaultOutput()).gooseSettingsLayers(root)
}

func handWrittenUncaptured(path, captured string) (bool, error) {
	return newCLIImporter(defaultOutput()).handWrittenUncaptured(path, captured)
}

func hasOwnConfig(cfg *config.Config, target string) bool {
	return newCLIImporter(defaultOutput()).hasOwnConfig(cfg, target)
}

func importAll(root string, cfg *config.Config) error {
	return importAllWithImporter(newCLIImporter(defaultOutput()), root, cfg)
}

func importAugmentPermissions(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importAugmentPermissions(root, dstDir)
}

func importClaudeAgents(root, dstDir string, layout claudeLayout) (int, error) {
	return newCLIImporter(defaultOutput()).importClaudeAgents(root, dstDir, layout)
}

func importClaudeHooks(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importClaudeHooks(root, dstDir)
}

func importClaudeLaunch(root string, src config.Sources, layout claudeLayout) (int, error) {
	return newCLIImporter(defaultOutput()).importClaudeLaunch(root, src, layout)
}

func importClaudeMCP(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importClaudeMCP(root, dstDir)
}

func importClaudeMCPWithSettings(root, dstDir, settingsDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importClaudeMCPWithSettings(root, dstDir, settingsDir)
}

func importClaudeSettingsOverlay(root, settingsDir string) (claudeSettingsImport, error) {
	return newCLIImporter(defaultOutput()).importClaudeSettingsOverlay(root, settingsDir)
}

func importCodebuddyCommand(data []byte, dst, name string) ([]byte, error) {
	return newCLIImporter(defaultOutput()).importCodebuddyCommand(data, dst, name)
}

func importCodebuddySettings(root, path string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importCodebuddySettings(root, path, src)
}

func importCodexAgents(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importCodexAgents(root, dstDir)
}

func importCodexConfig(root, hooksDst, mcpsDst string) (int, int, error) {
	return newCLIImporter(defaultOutput()).importCodexConfig(root, hooksDst, mcpsDst)
}

func importCodexRules(root, dstDir string, src config.Sources, opts importCodexOpts) (int, error) {
	return newCLIImporter(defaultOutput()).importCodexRules(root, dstDir, src, opts)
}

func importCodexSkills(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importCodexSkills(root, dstDir)
}

func importContinueMCPs(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importContinueMCPs(root, dstDir)
}

func importCopilotHooks(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importCopilotHooks(root, dstDir)
}

func importCrushHooks(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importCrushHooks(root, dstDir)
}

func importCursorWorktrees(root string, src config.Sources) (int, error) {
	return newCLIImporter(defaultOutput()).importCursorWorktrees(root, src)
}

func importFactoryDroids(srcDir, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importFactoryDroids(srcDir, dstDir)
}

func importFactoryHooks(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importFactoryHooks(root, dstDir)
}

func importFromAider(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromAider(root, src)
}

func importFromAmp(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromAmp(root, src)
}

func importFromAntigravity(root string, src config.Sources, cfg *config.Config) error {
	return newCLIImporter(defaultOutput()).importFromAntigravity(root, src, cfg)
}

func importFromClaude(root string, src config.Sources, layout claudeLayout) error {
	return newCLIImporter(defaultOutput()).importFromClaude(root, src, layout)
}

func importFromCline(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromCline(root, src)
}

// importFromCodex reads existing Codex config (AGENTS.md hierarchy,
// `.codex/agents/*.toml` (or legacy `.agents/agents/*.toml`),
// `.agents/skills/<name>/SKILL.md` (or legacy `.codex/skills/<name>/SKILL.md`), and
// `.codex/config.toml`, and `.codex/environments/environment.toml`) under root and writes specs into the configured
// source directories.
func importFromCodex(root string, src config.Sources) error {
	return importFromCodexWithOpts(root, src, importCodexOpts{})
}

// importFromCodexWithOpts is importFromCodex with explicit per-run opts.
// The CLI entry point fills opts from `import.codex.*` config keys.
func importFromCodexWithOpts(root string, src config.Sources, opts importCodexOpts) error {
	return newCLIImporter(defaultOutput()).importFromCodex(root, src, opts)
}

func importFromContinue(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromContinue(root, src)
}

func importFromCopilot(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromCopilot(root, src, nil)
}

func importFromCursor(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromCursor(root, src)
}

func importFromGemini(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromGemini(root, src)
}

func importFromJunie(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromJunie(root, src)
}

func importFromKimi(root string, src config.Sources, cfg *config.Config) error {
	return newCLIImporter(defaultOutput()).importFromKimi(root, src, cfg)
}

func importFromKiro(root string, cfg *config.Config) error {
	return newCLIImporter(defaultOutput()).importFromKiro(root, cfg)
}

func importFromOpencode(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromOpencode(root, src)
}

func importFromQoder(root string, cfg *config.Config) error {
	return newCLIImporter(defaultOutput()).importFromQoder(root, cfg)
}

func importFromQwen(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromQwen(root, src)
}

func importFromWarp(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromWarp(root, src)
}

func importFromWindsurf(root string, src config.Sources, cfg *config.Config) error {
	return newCLIImporter(defaultOutput()).importFromWindsurf(root, src, cfg)
}

func importFromZed(root string, src config.Sources) error {
	return newCLIImporter(defaultOutput()).importFromZed(root, src)
}

func importGeminiAgents(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importGeminiAgents(root, dstDir)
}

func importInlinedEntryPointRules(root, source string, cfg *config.Config) error {
	return newCLIImporter(defaultOutput()).importInlinedEntryPointRules(root, source, cfg)
}

func importKiloPermissions(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importKiloPermissions(root, dstDir)
}

func importKimiHooks(path string, records []map[string]any, dst string) error {
	return newCLIImporter(defaultOutput()).importKimiHooks(path, records, dst)
}

func importKiroAgentDocument(data []byte, canonicalName string, projectServers map[string]any) ([]byte, error) {
	return newCLIImporter(defaultOutput()).importKiroAgentDocument(data, canonicalName, projectServers)
}

func importKiroHooks(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importKiroHooks(root, dstDir)
}

func importNamespacedMarkdownCommands(src, dst, target string, fields specFields, transform func(data []byte, dst, name string) ([]byte, error)) (int, error) {
	return newCLIImporter(defaultOutput()).importNamespacedMarkdownCommands(src, dst, target, fields, transform)
}

func importOpencodeMCP(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importOpencodeMCP(root, dstDir)
}

func importOpencodePermissions(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importOpencodePermissions(root, dstDir)
}

func importPortableAgentKey(data []byte, dst, target, native, portable string, mergeExisting bool) ([]byte, error) {
	return newCLIImporter(defaultOutput()).importPortableAgentKey(data, dst, target, native, portable, mergeExisting)
}

func importPortableSettings(root, nativePath, dstDir string, shape portableSettingsShape) (int, error) {
	return newCLIImporter(defaultOutput()).importPortableSettings(root, nativePath, dstDir, shape)
}

func importProjectSourcePath(root, path string) (string, string, bool) {
	return newCLIImporter(defaultOutput()).importProjectSourcePath(root, path)
}

func importQoderMCP(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importQoderMCP(root, dstDir)
}

// importRulesDirectory walks srcDir for .md files and reclassifies each
// as a rule, agent, or skill based on filename prefix:
//
//	agent-<name>.md → <agentsDst>/<name>.md
//	skill-<name>.md → <skillsDst>/<name>.md
//	<name>.md       → <rulesDst>/<name>.md
//
// Subdirectories under srcDir are preserved as scope. A leading YAML
// frontmatter block, when present (Trae's rule and agent files carry
// `description` / `globs` / `alwaysApply`; Cline, Windsurf, and
// Continue's plain files carry none), is parsed with textedit.SplitMdcFrontmatter
// and its recognized fields captured back into the imported spec via
// rulesDirFileContent rather than left stuck in the body (#607: without
// this, importing a Trae file whose body now starts with its own
// frontmatter block doubled that block on the next sync). The leading
// `# <heading>\n\n` line the RulesDirectory family writes after any
// frontmatter (re-emitted on sync) is stripped from the body either way.
func importRulesDirectory(root, srcDir string, src config.Sources) (rulesDirCounts, error) {
	return importRulesDirectoryWith(root, srcDir, src, rulesDirImportOpts{})
}

func importRulesDirectoryWith(root, srcDir string, src config.Sources, opts rulesDirImportOpts) (rulesDirCounts, error) {
	return newCLIImporter(defaultOutput()).importRulesDirectoryWith(root, srcDir, src, opts)
}

func importScopedSkillFolders(root, nativeDir, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importScopedSkillFolders(root, nativeDir, dstDir)
}

func importScopedSkillFoldersFrom(root string, nativeDirs []string, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importScopedSkillFoldersFrom(root, nativeDirs, dstDir)
}

func importScopedTargetKeys(data []byte, dst, target string, keep ...string) ([]byte, error) {
	return newCLIImporter(defaultOutput()).importScopedTargetKeys(data, dst, target, keep...)
}

func importScopedTargetKeysKeeping(data []byte, dst, target string, keep []string, unwritten func(string) bool, overwrite bool) ([]byte, error) {
	return newCLIImporter(defaultOutput()).importScopedTargetKeysKeeping(data, dst, target, keep, unwritten, overwrite)
}

func importSourcePath(root, source string) string {
	return newCLIImporter(defaultOutput()).importSourcePath(root, source)
}

func importTraeHooks(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importTraeHooks(root, dstDir)
}

func importWarpWorkflows(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importWarpWorkflows(root, dstDir)
}

func importWindsurfHooks(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importWindsurfHooks(root, dstDir)
}

func importWindsurfMCP(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importWindsurfMCP(root, dstDir)
}

func importWindsurfPermissions(root, dstDir string, syncRoots adapters.GrantedRoots) (int, error) {
	return newCLIImporter(defaultOutput()).importWindsurfPermissions(root, dstDir, syncRoots)
}

func importWriteSpecMarkdown(path string, data []byte, mode fs.FileMode, fields specFields) error {
	return newCLIImporter(defaultOutput()).importWriteSpecMarkdown(path, data, mode, fields)
}

func importZedContextServers(root, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).importZedContextServers(root, dstDir)
}

func matchingCrushHook(path, event string, hook crushHookEntry) bool {
	return newCLIImporter(defaultOutput()).matchingCrushHook(path, event, hook)
}

func mergeSkillBodies(claudePath, codexPath string) error {
	return newCLIImporter(defaultOutput()).mergeSkillBodies(claudePath, codexPath)
}

func mirrorMainFile(root, srcName string) (mirrorResult, error) {
	return newCLIImporter(defaultOutput()).mirrorMainFile(root, srcName)
}

func normalizeKimiMarkdown(kind string, data []byte, fallback string) ([]byte, error) {
	return newCLIImporter(defaultOutput()).normalizeKimiMarkdown(kind, data, fallback)
}

func planOpencodeProvider(root string, sources config.Sources) (map[string]any, error) {
	return newCLIImporter(defaultOutput()).planOpencodeProvider(root, sources)
}

func quoteHashInSkillFrontmatter(path string) error {
	return newCLIImporter(defaultOutput()).quoteHashInSkillFrontmatter(path)
}

func readGrokConfig(path string) (map[string]any, error) {
	return newCLIImporter(defaultOutput()).readGrokConfig(path)
}

func readJSONMapAt(srcPath, mapKey string) (map[string]any, error) {
	return newCLIImporter(defaultOutput()).readJSONMapAt(srcPath, mapKey)
}

func readNativeJSON[T any](path string, jsonc bool) (T, bool, error) {
	return readNativeJSONWithImporter[T](newCLIImporter(defaultOutput()), path, jsonc)
}

func readNativeJSONBytes(path string, jsonc bool) ([]byte, bool, error) {
	return newCLIImporter(defaultOutput()).readNativeJSONBytes(path, jsonc)
}

func readVibeTOML(path string) (map[string]any, error) {
	return newCLIImporter(defaultOutput()).readVibeTOML(path)
}

func recordCodexSkillAssets(skillPath string, names []string) error {
	return newCLIImporter(defaultOutput()).recordCodexSkillAssets(skillPath, names)
}

func runImport(root, source string, cfg *config.Config) error {
	return runImportWithImporter(newCLIImporter(defaultOutput()), root, source, cfg)
}

func sliceMainFileByH2(root, srcName, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).sliceMainFileByH2(root, srcName, dstDir)
}

func uncapturedInstructions(cfg *config.Config, target string) bool {
	return newCLIImporter(defaultOutput()).uncapturedInstructions(cfg, target)
}

func writeAgentMD(path, name, description, body string) error {
	return newCLIImporter(defaultOutput()).writeAgentMD(path, name, description, body)
}

func writeCodexMCPs(servers map[string]codexMCPEntry, dstDir string) (int, error) {
	return newCLIImporter(defaultOutput()).writeCodexMCPs(servers, dstDir)
}

func writeCodexRule(dstDir, name, description, globs, body, source string, handWritten bool) error {
	return newCLIImporter(defaultOutput()).writeCodexRule(dstDir, name, description, globs, body, source, handWritten)
}

func writeKimiRule(dst, name, body, scope string) error {
	return newCLIImporter(defaultOutput()).writeKimiRule(dst, name, body, scope)
}
