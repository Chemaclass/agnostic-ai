package adapters

import (
	"maps"
	"path/filepath"
	"slices"
)

// copilotCLIMCPFile is the Copilot CLI MCP file, the one a path join gives
// on every platform.
var copilotCLIMCPFile = filepath.Join(".github", "mcp.json")

// targetMarkers maps each canonical target to filesystem paths that
// indicate the project already uses that CLI. A target is "detected"
// when at least one of its markers exists. Markers are chosen to be
// exclusive (no shared root files like AGENTS.md) so detection does not
// over-tick. A root CLAUDE.md or GEMINI.md qualifies: each is written by
// one target only, and it is the most common trace of an existing setup.
//
// Goose shares `.agents/plugins/` with Antigravity; only its nested hook file counts.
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
	"opencode":    {".opencode", "opencode.json", "opencode.jsonc"},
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

// TargetMarkers returns a copy of the paths that show tool is set up in a
// project, or nil when tool has none.
func TargetMarkers(tool string) []string {
	return slices.Clone(targetMarkers[tool])
}

// MarkedTargets returns every tool that has markers, sorted by name.
func MarkedTargets() []string {
	return slices.Sorted(maps.Keys(targetMarkers))
}
