package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// lintGitignoreCommitTargets flags a `<target>:<kind>` gitignore.commit
// entry whose target is not configured (LINT017, warning). The entry
// then commits nothing, and a misspelled target keeps the files a cloud
// agent reads out of Git with no other sign.
// source names the config file an entry is written in.
func lintGitignoreCommitTargets(cfg *config.Config, source func(entry string) string) []lintFinding {
	if cfg == nil {
		return nil
	}
	var out []lintFinding
	for _, entry := range cfg.Gitignore.Commit {
		target, _, scoped := strings.Cut(entry, ":")
		if scoped && !slices.Contains(cfg.Targets, target) {
			out = append(out, lintFinding{
				Code: "LINT017", Severity: lintWarn, Path: source(entry),
				Message: fmt.Sprintf("gitignore.commit: %q names %s, which is not in targets, so it commits nothing", entry, target),
			})
		}
	}
	return out
}

// gitignoreCommitSource returns a lookup from a gitignore.commit entry to
// the config file under root that holds it: the personal override when
// it lists the entry, else the project config under the name it has on
// disk. `lint --files` filters findings by this path.
func gitignoreCommitSource(root string) func(entry string) string {
	base := config.ConfigFileName
	if found, _, err := config.ResolveConfigPath(root); err == nil {
		base = filepath.Base(found)
	}
	var local struct {
		Gitignore struct {
			Commit []string `yaml:"commit"`
		} `yaml:"gitignore"`
	}
	if data, err := os.ReadFile(filepath.Join(root, config.LocalOverrideFileName)); err == nil {
		_ = yaml.Unmarshal(data, &local)
	}
	return func(entry string) string {
		if slices.Contains(local.Gitignore.Commit, entry) {
			return config.LocalOverrideFileName
		}
		return base
	}
}
