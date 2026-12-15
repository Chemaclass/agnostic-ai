package importer

import (
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

// claudeLayout is where a project's Claude Code files actually live.
// `sync` honors outputs.claude.dir and the per-kind keys, so import and
// doctor have to read the tree sync wrote rather than the default one,
// or a project that moved the directory cannot round-trip (#852).
type claudeLayout struct {
	Dir, rules, Commands, Agents, Skills string
}

// DefaultClaudeLayout is the layout with no overrides configured. It is
// what every caller gets when no config is available.
func DefaultClaudeLayout() claudeLayout {
	return claudeLayout{
		Dir:      claudeDir,
		rules:    filepath.Join(claudeDir, "rules"),
		Commands: filepath.Join(claudeDir, "commands"),
		Agents:   filepath.Join(claudeDir, "agents"),
		Skills:   filepath.Join(claudeDir, "skills"),
	}
}

// ClaudeLayoutFor resolves the layout from cfg by asking the adapter
// where it writes, rather than re-deriving the override rules here.
// The adapter's own NativeArtifacts is the single source of truth, so
// a future per-kind key cannot move emission without moving import
// with it.
func ClaudeLayoutFor(cfg *config.Config) claudeLayout {
	layout := DefaultClaudeLayout()
	if cfg == nil {
		return layout
	}
	if out, ok := cfg.Outputs["claude"]; ok && out.Dir != "" {
		layout.Dir = filepath.Clean(filepath.FromSlash(out.Dir))
	}
	for _, artifact := range adapters.NativeArtifactsFor("claude", cfg) {
		dir := filepath.Clean(strings.TrimSuffix(artifact.Location, "/"))
		switch artifact.Label {
		case "Rules":
			layout.rules = dir
		case "Commands":
			layout.Commands = dir
		case "Agents":
			layout.Agents = dir
		case "Skills":
			layout.Skills = dir
		}
	}
	return layout
}
