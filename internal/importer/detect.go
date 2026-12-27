package importer

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// targetChoice is one selectable AI CLI target shown to the user and
// written to agnostic-ai.yaml.
type targetChoice struct {
	Name string // canonical name written to the config
	Desc string // short human description shown in prompts
}

// AllTargets is the canonical target list, in display + emit order.
// Single source of truth for renderConfig and the interactive prompt.
var AllTargets = []targetChoice{
	{Name: "codebuddy", Desc: "CodeBuddy Code (Tencent)"},
	{Name: "claude", Desc: "Claude Code (Anthropic)"},
	{Name: "codex", Desc: "Codex CLI (OpenAI)"},
	{Name: "gemini", Desc: "Gemini CLI (Google)"},
	{Name: "qwen", Desc: "Qwen Code (Alibaba)"},
	{Name: "cursor", Desc: "Cursor (cursor.com)"},
	{Name: "copilot", Desc: "GitHub Copilot"},
	{Name: "aider", Desc: "Aider (aider.chat)"},
	{Name: "cline", Desc: "Cline (VSCode extension)"},
	{Name: "windsurf", Desc: "Windsurf / Devin Desktop"},
	{Name: "continue", Desc: "Continue (continue.dev)"},
	{Name: "amp", Desc: "Amp (Sourcegraph)"},
	{Name: "zed", Desc: "Zed editor"},
	{Name: "warp", Desc: "Warp terminal"},
	{Name: "opencode", Desc: "OpenCode"},
	{Name: "antigravity", Desc: "Google Antigravity"},
	{Name: "junie", Desc: "Junie (JetBrains)"},
	{Name: "kiro", Desc: "Kiro (AWS)"},
	{Name: "crush", Desc: "Crush (Charm)"},
	{Name: "trae", Desc: "Trae (ByteDance)"},
	{Name: "vibe", Desc: "Mistral Vibe"},
	{Name: "kimi", Desc: "Kimi Code CLI"},
	{Name: "qoder", Desc: "Qoder (Alibaba)"},
	{Name: "pi", Desc: "Pi coding agent"},
	{Name: "openhands", Desc: "OpenHands (All Hands)"},
	{Name: "factory", Desc: "Factory Droid"},
	{Name: "kilo", Desc: "Kilo Code"},
	{Name: "jules", Desc: "Jules (Google, cloud; closes December 31, 2026)"},
	{Name: "goose", Desc: "Goose (Block)"},
	{Name: "grok", Desc: "Grok Build (explicit instructions policy)"},
	{Name: "augment", Desc: "Augment Code"},
	{Name: "ellipsis", Desc: "Ellipsis (code review, environment)"},
}

// FilterToCanonicalOrder returns the subset of AllTargets whose names
// appear in picked, preserving AllTargets order.
func FilterToCanonicalOrder(picked map[string]bool) []string {
	out := make([]string, 0, len(picked))
	for _, t := range AllTargets {
		if picked[t.Name] {
			out = append(out, t.Name)
		}
	}
	return out
}

func goosePluginPresent(root string, files projectfs.Access) bool {
	dir := filepath.Join(root, goosePluginsDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if projectfs.RegularFileInsideWithAccess(root, filepath.Join(dir, entry.Name(), "hooks", "hooks.json"), files) {
			return true
		}
	}
	return false
}

func DetectExistingTargetsWithAccess(root string, files projectfs.Access) []string {
	picked := map[string]bool{}
	for _, t := range AllTargets {
		if t.Name == "goose" && goosePluginPresent(root, files) {
			picked[t.Name] = true
			continue
		}
		for _, marker := range adapters.TargetMarkers(t.Name) {
			if markerPresent(root, marker, files) {
				picked[t.Name] = true
				break
			}
		}
	}
	return FilterToCanonicalOrder(picked)
}

// rootFileMarkers are config files that count as markers. Unlike the
// tool directories, they are ordinary names a project may symlink, so a
// link that leaves the project does not count: detection alone never
// widens what `import all` reads. Importers apply the same rule to their
// entry-file reads under `import all` (readEntryFile).
var rootFileMarkers = map[string]bool{"CLAUDE.md": true, "GEMINI.md": true, copilotCLIMCPFile: true}

// markerPresent reports whether marker exists under root. A root entry
// file must be a regular file, or a symlink that resolves to one inside
// root.
func markerPresent(root, marker string, files projectfs.Access) bool {
	path := filepath.Join(root, marker)
	if !rootFileMarkers[marker] {
		_, err := os.Stat(path)
		return err == nil
	}
	return projectfs.RegularFileInsideWithAccess(root, path, files)
}

// ImportSourceNames lists every source runImport dispatches. Both the
// help text and multi-source validation read it, so the two cannot
// disagree: when they were separate lists, `import antigravity codex`
// failed with an error that named antigravity as supported (#905).
var ImportSourceNames = []string{
	"codebuddy",
	"aider", "amp", "antigravity", "augment", "claude", "cline", "codex", "continue",
	"copilot", "crush", "cursor", "ellipsis", "factory", "gemini", "qwen", "goose", "grok", "junie", "kilo", "kiro",
	"kimi", "opencode", "openhands", "pi", "qoder", "trae", "vibe", "warp", "windsurf", "zed",
}

// IsKnownImportSource reports whether source is dispatched by runImport.
func IsKnownImportSource(source string) bool {
	return slices.Contains(ImportSourceNames, source)
}

// DetectImportSources splits the targets detected under root into the
// ones runImport dispatches and the ones it has no importer for.
// Detection covers every target because `init` and the sync picker use
// it too, so every import path filters through here: `import all` once
// tried openhands and factory and failed on each (#1052).
func DetectImportSources(root string) (importable, unsupported []string) {
	return DetectImportSourcesWithAccess(root, projectfs.Access{})
}

func DetectImportSourcesWithAccess(root string, files projectfs.Access) (importable, unsupported []string) {
	for _, t := range DetectExistingTargetsWithAccess(root, files) {
		if IsKnownImportSource(t) {
			importable = append(importable, t)
		} else {
			unsupported = append(unsupported, t)
		}
	}
	return importable, unsupported
}
