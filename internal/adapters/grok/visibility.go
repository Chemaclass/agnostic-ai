package grok

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func validateRulesVisible(rules []spec.Entry, cfg *config.Config, opts emit.RulesDirOpts) error {
	return validateRulesVisibleWithSession(nil, rules, cfg, opts)
}

func validateRulesVisibleWithSession(sess *emit.Session, rules []spec.Entry, cfg *config.Config, opts emit.RulesDirOpts) error {
	if len(rules) == 0 {
		return nil
	}
	if err := refuseIgnoredRules(rules, cfg); err != nil {
		return err
	}
	layout, err := sess.ProjectFileAccess().Git.LayoutAt(".")
	if err != nil {
		return nil
	}
	root, err := config.ResolveSourceAlias(layout.Toplevel)
	if err != nil {
		return fmt.Errorf("%s: %w", layout.Toplevel, err)
	}
	managedIgnore := cfg.Gitignore.Path
	if managedIgnore == "" {
		managedIgnore = ".gitignore"
	}
	managedIgnore, err = resolveVisibilityPath(sess, managedIgnore)
	if err != nil {
		return fmt.Errorf("grok managed ignore path: %w", err)
	}

	rootIgnore := filepath.Join(root, ".gitignore")
	data, err := os.ReadFile(rootIgnore)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("%s: %w", rootIgnore, err)
	}
	if cfg.Gitignore.Enabled && filepath.Clean(rootIgnore) == filepath.Clean(managedIgnore) {
		data = withoutManagedIgnore(data)
		for _, pattern := range cfg.Gitignore.Allow {
			data = append(data, []byte("\n!"+pattern)...)
		}
	}
	// Lines after the root file's come from the global ignore file.
	rootLines := len(strings.Split(string(data), "\n"))
	globalPath := grokGlobalIgnorePath()
	if globalPath != "" {
		global, err := os.ReadFile(globalPath)
		if err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("%s: %w", globalPath, err)
		}
		data = append(data, append([]byte("\n"), global...)...)
	}
	paths := make([]string, len(rules))
	queries := make([]string, len(rules))
	for i, rule := range rules {
		path := filepath.Join(emit.RulesDirectoryEntryDir(opts, rule), rule.Name+".md")
		abs, err := resolveVisibilityPath(sess, path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		rel, err := filepath.Rel(root, abs)
		if err != nil || emit.ScopeEscapesRoot(rel) {
			return fmt.Errorf("%s: grok rule must stay inside the Git worktree", path)
		}
		nativeRel, err := lexicalVisibilityPath(path, root, layout.Prefix)
		if err != nil || emit.ScopeEscapesRoot(nativeRel) {
			return fmt.Errorf("%s: grok rule must stay inside the Git worktree", path)
		}
		paths[i], queries[i] = path, filepath.ToSlash(nativeRel)
	}
	ignored, err := gitquery.IgnoreMatches(data, queries)
	if err != nil {
		return fmt.Errorf("grok check instruction visibility: %w", err)
	}
	for i, path := range paths {
		if match, ok := ignored[queries[i]]; ok {
			source := "the root .gitignore"
			if match.Line > rootLines {
				source = globalPath
			}
			return fmt.Errorf("%s: Grok skips ignored rule files, and %s ignores it with %q; remove grok from targets, remove that pattern, or re-include the file and its parent folders, then sync again", path, source, match.Pattern)
		}
	}
	return nil
}

// refuseIgnoredRules rejects a config whose managed .gitignore would hide
// the rules Grok reads.
func refuseIgnoredRules(rules []spec.Entry, cfg *config.Config) error {
	if len(rules) > 0 && cfg.Gitignore.Enabled && !slices.Contains(cfg.Gitignore.CommitKinds(target), config.GitignoreInstructions) {
		return &emit.Refusal{Err: errors.New("project rules cannot be Git-ignored; set gitignore.commit: [grok:instructions] or explicitly disable gitignore management")}
	}
	return nil
}

func lexicalVisibilityPath(path, root, prefix string) (string, error) {
	if !filepath.IsAbs(path) {
		return filepath.Join(filepath.FromSlash(prefix), path), nil
	}
	lexicalRoot := root
	for ancestor := filepath.Dir(path); ; ancestor = filepath.Dir(ancestor) {
		if resolved, err := config.ResolveSourceAlias(ancestor); err == nil && filepath.Clean(resolved) == root {
			lexicalRoot = ancestor
		}
		if filepath.Dir(ancestor) == ancestor {
			break
		}
	}
	return filepath.Rel(lexicalRoot, path)
}

func resolveVisibilityPath(sess *emit.Session, path string) (string, error) {
	// Git names the project's worktree, even from a preview copy.
	abs, err := sess.ProjectAbs(path)
	if err != nil {
		return "", err
	}
	for ancestor := abs; ; ancestor = filepath.Dir(ancestor) {
		resolved, err := config.ResolveSourceAlias(ancestor)
		if err == nil {
			tail, err := filepath.Rel(ancestor, abs)
			if err != nil {
				return "", err
			}
			return filepath.Join(resolved, tail), nil
		}
		if info, statErr := os.Lstat(ancestor); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", err
		}
		if !os.IsNotExist(err) || filepath.Dir(ancestor) == ancestor {
			return "", err
		}
	}
}

func withoutManagedIgnore(data []byte) []byte {
	var out []string
	managed := false
	for _, line := range strings.Split(string(data), "\n") {
		marker := strings.TrimSuffix(line, "\r")
		if marker == "# >>> agnostic-ai (managed) >>>" {
			managed = true
			continue
		}
		if marker == "# <<< agnostic-ai (managed) <<<" {
			managed = false
			continue
		}
		if !managed {
			out = append(out, line)
		}
	}
	return []byte(strings.Join(out, "\n"))
}

func grokGlobalIgnorePath() string {
	if path := gitquery.ExcludesFile(); path != "" {
		return path
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".gitignore")
	}
	return ""
}
