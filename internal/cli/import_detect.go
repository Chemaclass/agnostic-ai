package cli

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// targetChoice is one selectable AI CLI target shown to the user and
// written to agnostic-ai.yaml.
type targetChoice struct {
	Name string // canonical name written to the config
	Desc string // short human description shown in prompts
}

// allTargets is the canonical target list, in display + emit order.
// Single source of truth for renderConfig and the interactive prompt.
var allTargets = []targetChoice{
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
	{Name: "jules", Desc: "Jules (Google, cloud)"},
	{Name: "goose", Desc: "Goose (Block)"},
	{Name: "grok", Desc: "Grok Build (explicit instructions policy)"},
	{Name: "augment", Desc: "Augment Code"},
	{Name: "ellipsis", Desc: "Ellipsis (code review, environment)"},
}

// filterToCanonicalOrder returns the subset of allTargets whose names
// appear in picked, preserving allTargets order.
func filterToCanonicalOrder(picked map[string]bool) []string {
	out := make([]string, 0, len(picked))
	for _, t := range allTargets {
		if picked[t.Name] {
			out = append(out, t.Name)
		}
	}
	return out
}

// targetMarkers maps each canonical target to filesystem paths that
// indicate the project already uses that CLI. A target is "detected"
// when at least one of its markers exists. Markers are chosen to be
// exclusive (no shared root files like AGENTS.md) so detection does not
// over-tick. A root CLAUDE.md or GEMINI.md qualifies: each is written by
// one target only, and it is the most common trace of an existing setup.
//
// Goose shares `.agents/plugins/` with Antigravity; only its nested hook file counts.
// OpenCode leaves out `opencode.jsonc`: neither import nor sync reads it.
var targetMarkers = map[string][]string{
	"codebuddy":   {".codebuddy", "CODEBUDDY.md"},
	"claude":      {".claude", "CLAUDE.md"},
	"codex":       {".codex", ".agents/agents"},
	"gemini":      {".gemini", "GEMINI.md"},
	"qwen":        {".qwen", "QWEN.md"},
	"cursor":      {".cursor"},
	"copilot":     {".github/copilot-instructions.md", ".github/instructions", ".github/copilot/settings.json", copilotCLIMCPFile},
	"aider":       {".aider.conf.yml", ".aider.conf.yaml"},
	"cline":       {".cline", ".clinerules"},
	"windsurf":    {".devin", ".windsurf"},
	"continue":    {".continue"},
	"amp":         {".amp"},
	"zed":         {".zed"},
	"warp":        {".warp"},
	"opencode":    {".opencode", "opencode.json"},
	"antigravity": {".agent", ".agents/rules"},
	"junie":       {".junie"},
	"kiro":        {".kiro"},
	"crush":       {"crush.json", ".crush"},
	"trae":        {".trae"},
	"qoder":       {".qoder"},
	"vibe":        {".vibe"},
	"kimi":        {".kimi-code"},
	"pi":          {".pi"},
	"openhands":   {".openhands"},
	"factory":     {".factory"},
	"grok":        {".grok"},
	"kilo":        {".kilo", "kilo.jsonc", ".kilocode", ".kilocodeignore"},
	"goose":       {".goosehints", ".agents/REVIEW.md"},
	"augment":     {".augment", ".augment-guidelines", ".augmentignore"},
	"ellipsis":    {".ellipsis"},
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

func detectExistingTargetsWithAccess(root string, files projectfs.Access) []string {
	picked := map[string]bool{}
	for _, t := range allTargets {
		if t.Name == "goose" && goosePluginPresent(root, files) {
			picked[t.Name] = true
			continue
		}
		for _, marker := range targetMarkers[t.Name] {
			if markerPresent(root, marker, files) {
				picked[t.Name] = true
				break
			}
		}
	}
	return filterToCanonicalOrder(picked)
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

// importSourceNames lists every source runImport dispatches. Both the
// help text and multi-source validation read it, so the two cannot
// disagree: when they were separate lists, `import antigravity codex`
// failed with an error that named antigravity as supported (#905).
var importSourceNames = []string{
	"codebuddy",
	"aider", "amp", "antigravity", "augment", "claude", "cline", "codex", "continue",
	"copilot", "crush", "cursor", "ellipsis", "factory", "gemini", "qwen", "goose", "grok", "junie", "kilo", "kiro",
	"kimi", "opencode", "openhands", "pi", "qoder", "trae", "vibe", "warp", "windsurf", "zed",
}

// isKnownImportSource reports whether source is dispatched by runImport.
func isKnownImportSource(source string) bool {
	return slices.Contains(importSourceNames, source)
}

// detectImportSources splits the targets detected under root into the
// ones runImport dispatches and the ones it has no importer for.
// Detection covers every target because `init` and the sync picker use
// it too, so every import path filters through here: `import all` once
// tried openhands and factory and failed on each (#1052).
func detectImportSources(root string) (importable, unsupported []string) {
	return detectImportSourcesWithAccess(root, projectfs.Access{})
}

func detectImportSourcesWithAccess(root string, files projectfs.Access) (importable, unsupported []string) {
	for _, t := range detectExistingTargetsWithAccess(root, files) {
		if isKnownImportSource(t) {
			importable = append(importable, t)
		} else {
			unsupported = append(unsupported, t)
		}
	}
	return importable, unsupported
}
