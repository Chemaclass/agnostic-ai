package cli

import (
	"io/fs"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

func captureHelperFiles(root, tool string, exclude ...string) ([]string, error) {
	return newDefaultImportTestImporter().captureHelperFiles(root, tool, exclude...)
}

func captureHookScripts(root, tool string) error {
	return newDefaultImportTestImporter().captureHookScripts(root, tool)
}

func flatSkillPaths(dir, scope string) map[string]string {
	return newDefaultImportTestImporter().flatSkillPaths(dir, scope)
}

func handWrittenUncaptured(path, captured string) (bool, error) {
	return newDefaultImportTestImporter().handWrittenUncaptured(path, captured)
}

func hasOwnConfig(cfg *config.Config, target string) bool {
	return newDefaultImportTestImporter().hasOwnConfig(cfg, target)
}

func importAugmentPermissions(root, dstDir string) (int, error) {
	im := newDefaultImportTestImporter()
	snapshot, err := im.readAugmentImport(root)
	if err != nil || snapshot == nil {
		return 0, err
	}
	return im.importAugmentPermissions(snapshot.path, dstDir, snapshot.permissions)
}

func importClaudeHooks(root, dstDir string) (int, error) {
	return newDefaultImportTestImporter().importClaudeHooks(root, dstDir)
}

func importClaudeMCP(root, dstDir string) (int, error) {
	return newDefaultImportTestImporter().importClaudeMCP(root, dstDir)
}

func importClaudeMCPWithSettings(root, dstDir, settingsDir string) (int, error) {
	return newDefaultImportTestImporter().importClaudeMCPWithSettings(root, dstDir, settingsDir)
}

func importClaudeSettingsOverlay(root, settingsDir string) (claudeSettingsImport, error) {
	return newDefaultImportTestImporter().importClaudeSettingsOverlay(root, settingsDir)
}

func importCodebuddyCommand(data []byte, dst, name string) ([]byte, error) {
	return newDefaultImportTestImporter().importCodebuddyCommand(data, dst, name)
}

func importCodebuddySettings(root, path string, src config.Sources) error {
	return newDefaultImportTestImporter().importCodebuddySettings(root, path, src)
}

func importCodexAgents(root, dstDir string) (int, error) {
	return newDefaultImportTestImporter().importCodexAgents(root, dstDir)
}

func importCodexSkills(root, dstDir string) (int, error) {
	return newDefaultImportTestImporter().importCodexSkills(root, dstDir)
}

func importContinueMCPs(root, dstDir string) (int, error) {
	return newDefaultImportTestImporter().importContinueMCPs(root, dstDir)
}

func importCrushHooks(root, dstDir string) (int, error) {
	return newDefaultImportTestImporter().importCrushHooks(root, dstDir)
}

func importCursorWorktrees(root string, src config.Sources) (int, error) {
	return newDefaultImportTestImporter().importCursorWorktrees(root, src)
}

func importFactoryDroids(srcDir, dstDir string) (int, error) {
	return newDefaultImportTestImporter().importFactoryDroids(srcDir, dstDir)
}

func importFactoryHooks(root, dstDir string) (int, error) {
	count, _, err := newDefaultImportTestImporter().importFactoryHooks(root, dstDir)
	return count, err
}

func importFromAider(root string, src config.Sources) error {
	return newDefaultImportTestImporter().importFromAider(root, src, nil)
}

func importFromAmp(root string, src config.Sources) error {
	return newDefaultImportTestImporter().importFromAmp(root, src, nil)
}

func importFromAntigravity(root string, src config.Sources, cfg *config.Config) error {
	return newDefaultImportTestImporter().importFromAntigravity(root, src, cfg)
}

func importFromClaude(root string, src config.Sources, layout claudeLayout) error {
	return newDefaultImportTestImporter().importFromClaude(root, src, layout)
}

func importFromCline(root string, src config.Sources) error {
	return newDefaultImportTestImporter().importFromCline(root, src)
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
	return newDefaultImportTestImporter().importFromCodex(root, src, opts)
}

func importFromContinue(root string, src config.Sources) error {
	return newDefaultImportTestImporter().importFromContinue(root, src)
}

func importFromCopilot(root string, src config.Sources) error {
	return newDefaultImportTestImporter().importFromCopilot(root, src, nil)
}

func importFromCursor(root string, src config.Sources) error {
	return newDefaultImportTestImporter().importFromCursor(root, src)
}

func importFromGemini(root string, src config.Sources) error {
	return newDefaultImportTestImporter().importFromGemini(root, src)
}

func importFromJunie(root string, src config.Sources) error {
	return newDefaultImportTestImporter().importFromJunie(root, src)
}

func importFromKiro(root string, cfg *config.Config) error {
	return newDefaultImportTestImporter().importFromKiro(root, cfg)
}

func importFromOpencode(root string, src config.Sources) error {
	return newDefaultImportTestImporter().importFromOpencode(root, src)
}

func importFromQwen(root string, src config.Sources) error {
	return newDefaultImportTestImporter().importFromQwen(root, src)
}

func importFromWarp(root string, src config.Sources) error {
	return newDefaultImportTestImporter().importFromWarp(root, src)
}

func importFromWindsurf(root string, src config.Sources, cfg *config.Config) error {
	return newDefaultImportTestImporter().importFromWindsurf(root, src, cfg)
}

func importFromZed(root string, src config.Sources) error {
	return newDefaultImportTestImporter().importFromZed(root, src)
}

func importGeminiAgents(root, dstDir string) (int, error) {
	return newDefaultImportTestImporter().importGeminiAgents(root, dstDir)
}

func importKiloPermissions(root, dstDir string) (int, error) {
	return newDefaultImportTestImporter().importKiloPermissions(root, dstDir)
}

func importKimiHooks(path string, records []map[string]any, dst string) error {
	return newDefaultImportTestImporter().importKimiHooks(path, records, dst)
}

func importKiroAgentDocument(data []byte, canonicalName string, projectServers map[string]any) ([]byte, error) {
	return newDefaultImportTestImporter().importKiroAgentDocument(data, canonicalName, projectServers)
}

func importKiroHooks(root, dstDir string) (int, error) {
	return newDefaultImportTestImporter().importKiroHooks(root, dstDir)
}

func importNamespacedMarkdownCommands(src, dst, target string, fields specFields, transform func(data []byte, dst, name string) ([]byte, error)) (int, error) {
	return newDefaultImportTestImporter().importNamespacedMarkdownCommands(src, dst, target, fields, transform)
}

func importOpencodePermissions(root, dstDir string) (int, error) {
	im := newDefaultImportTestImporter()
	native, err := im.readOpencodeProjectConfig(root)
	if err != nil {
		return 0, err
	}
	return im.importOpencodePermissions(native, dstDir)
}

func importPortableAgentKey(data []byte, dst, target, native, portable string, mergeExisting bool) ([]byte, error) {
	return newDefaultImportTestImporter().importPortableAgentKey(data, dst, target, native, portable, mergeExisting)
}

func importPortableSettings(root, nativePath, dstDir string, shape portableSettingsShape) (int, error) {
	return newDefaultImportTestImporter().importPortableSettings(root, nativePath, dstDir, shape)
}

func importProjectSourcePath(root, path string) (string, string, bool) {
	return newDefaultImportTestImporter().importProjectSourcePath(root, path)
}

func importQoderMCP(root, dstDir string) (int, error) {
	return newDefaultImportTestImporter().importQoderMCP(root, dstDir)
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
	return newDefaultImportTestImporter().importRulesDirectoryWith(root, srcDir, src, opts)
}

func importScopedSkillFolders(root, nativeDir, dstDir string) (int, error) {
	return newDefaultImportTestImporter().importScopedSkillFolders(root, nativeDir, dstDir)
}

func importScopedSkillFoldersFrom(root string, nativeDirs []string, dstDir string) (int, error) {
	return newDefaultImportTestImporter().importScopedSkillFoldersFrom(root, nativeDirs, dstDir)
}

func importScopedTargetKeys(data []byte, dst, target string, keep ...string) ([]byte, error) {
	return newDefaultImportTestImporter().importScopedTargetKeys(data, dst, target, keep...)
}

func importScopedTargetKeysKeeping(data []byte, dst, target string, keep []string, unwritten func(string) bool, overwrite bool) ([]byte, error) {
	return newDefaultImportTestImporter().importScopedTargetKeysKeeping(data, dst, target, keep, unwritten, overwrite)
}

func importSourcePath(root, source string) string {
	return newDefaultImportTestImporter().importSourcePath(root, source)
}

func importTraeHooks(root, dstDir string) (int, error) {
	return newDefaultImportTestImporter().importTraeHooks(root, dstDir)
}

func importWarpWorkflows(root, dstDir string) (int, error) {
	return newDefaultImportTestImporter().importWarpWorkflows(root, dstDir)
}

func importWindsurfHooks(root, dstDir string) (int, error) {
	return newDefaultImportTestImporter().importWindsurfHooks(root, dstDir)
}

func importWindsurfPermissions(root, dstDir string, syncRoots adapters.GrantedRoots) (int, error) {
	return newDefaultImportTestImporter().importWindsurfPermissions(root, dstDir, syncRoots)
}

func importWriteSpecMarkdown(path string, data []byte, mode fs.FileMode, fields specFields) error {
	return newDefaultImportTestImporter().importWriteSpecMarkdown(path, data, mode, fields)
}

func matchingCrushHook(path, event string, hook crushHookEntry) bool {
	return newDefaultImportTestImporter().matchingCrushHook(path, event, hook)
}

func mergeSkillBodies(claudePath, codexPath string) error {
	return newDefaultImportTestImporter().mergeSkillBodies(claudePath, codexPath)
}

func mirrorMainFile(root, srcName string) (mirrorResult, error) {
	return newDefaultImportTestImporter().mirrorMainFile(root, srcName)
}

func normalizeKimiMarkdown(kind string, data []byte, fallback string) ([]byte, error) {
	return newDefaultImportTestImporter().normalizeKimiMarkdown(kind, data, fallback)
}

func quoteHashInSkillFrontmatter(path string) error {
	return newDefaultImportTestImporter().quoteHashInSkillFrontmatter(path)
}

func readNativeJSON[T any](path string, jsonc bool) (T, bool, error) {
	return readNativeJSONWithImporter[T](newDefaultImportTestImporter(), path, jsonc)
}

func readNativeJSONBytes(path string, jsonc bool) ([]byte, bool, error) {
	return newDefaultImportTestImporter().readNativeJSONBytes(path, jsonc)
}

func recordCodexSkillAssets(skillPath string, names []string) error {
	return newDefaultImportTestImporter().recordCodexSkillAssets(skillPath, names)
}

func writeAgentMD(path, name, description, body string) error {
	return newDefaultImportTestImporter().writeAgentMD(path, name, description, body)
}

func writeCodexMCPs(servers map[string]codexMCPEntry, dstDir string) (int, error) {
	return newDefaultImportTestImporter().writeCodexMCPs(servers, dstDir)
}

func writeCodexRule(dstDir, name, description, globs, body, source string, handWritten bool) error {
	return newDefaultImportTestImporter().writeCodexRule(dstDir, name, description, globs, body, source, handWritten)
}

func writeKimiRule(dst, name, body, scope string) error {
	return newDefaultImportTestImporter().writeKimiRule(dst, name, body, scope)
}

func importOpencodeMCPForTest(im importer, root, dstDir string) error {
	native, err := im.readOpencodeProjectConfig(root)
	if err != nil {
		return err
	}
	mcp, isV2, err := readOpencodeMCP(native)
	if err != nil || isV2 {
		return err
	}
	_, err = im.writeOpencodeMCPSpecs(mcp, dstDir)
	return err
}
