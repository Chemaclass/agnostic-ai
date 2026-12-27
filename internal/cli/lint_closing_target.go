package cli

import (
	"os"
	"path/filepath"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// closingTargets are the targets a later release removes because the
// vendor closes the tool, with what the user should know.
var closingTargets = map[string]string{
	// https://jules.google/docs/changelog/#jules-turndown
	"jules": "Google closes Jules on December 31, 2026, and a later release removes this target; remove jules from targets. AGENTS.md stays while another selected tool, such as codex, uses it; otherwise sync removes it",
}

// openTargetNames is allTargetNames without closingTargets.
func openTargetNames() []string {
	return slices.DeleteFunc(allTargetNames(), func(target string) bool {
		_, closing := closingTargets[target]
		return closing
	})
}

// lintClosingTargets reports each selected target whose tool closes
// (LINT075, warning), naming path as the file that selects it.
func lintClosingTargets(cfg *config.Config, path string) []lintFinding {
	if cfg == nil {
		return nil
	}
	var out []lintFinding
	for _, target := range slices.Compact(slices.Sorted(slices.Values(cfg.Targets))) {
		if message, ok := closingTargets[target]; ok {
			out = append(out, lintFinding{Code: "LINT075", Severity: lintWarn, Path: path, Message: "targets: " + message})
		}
	}
	return out
}

func noteClosingTargets(cfg *config.Config, root string, outputs ...runOutput) {
	notes := selectOutput(outputs).Notes
	for _, f := range lintClosingTargets(cfg, targetsSource(root)) {
		notes.Project(f.Path + ": " + f.Message)
	}
}

// targetsSource names the config file whose targets list is in effect:
// the local file replaces the base list whole when it sets the key.
func targetsSource(root string) string {
	if data, err := os.ReadFile(filepath.Join(root, config.LocalOverrideFileName)); err == nil {
		var local map[string]any
		if yaml.Unmarshal(data, &local) == nil {
			if _, set := local["targets"]; set {
				return config.LocalOverrideFileName
			}
		}
	}
	if base, _, err := config.ResolveConfigPath(root); err == nil {
		return filepath.Base(base)
	}
	return config.ConfigFileName
}
