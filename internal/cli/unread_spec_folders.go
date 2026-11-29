package cli

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

// unreadSpecFolder is a folder under `.agnostic-ai/` whose name is one
// edit away from a spec folder, such as `rule/` for `rules/`. Sync reads
// only the folders `sources` names, so the specs in it reach no tool.
type unreadSpecFolder struct {
	Path, Message string
}

// unreadSpecFolders lists the misnamed spec folders under root's source
// directory. Only a near miss that holds a spec file is reported: other
// folders there belong to the project.
func unreadSpecFolders(root string, cfg *config.Config) ([]unreadSpecFolder, error) {
	if cfg == nil {
		return nil, nil
	}
	base := filepath.Join(root, config.SourceBaseDir)
	entries, err := os.ReadDir(base)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("%s: %w", base, err)
	}
	s := cfg.Sources
	// read holds the spec folders directly under the base directory, the
	// names a mistyped folder is compared with. used holds every folder
	// there that a source lives in, at any depth: sync reads those.
	var read, used []string
	for _, source := range []string{s.Agents, s.Skills, s.Rules, s.Hooks, s.MCPs, s.Commands, s.Settings, s.Reviews, s.Environments, s.Ignore} {
		rel, err := filepath.Rel(config.SourceBaseDir, filepath.FromSlash(source))
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		first, _, nested := strings.Cut(rel, string(filepath.Separator))
		used = append(used, first)
		if !nested {
			read = append(read, first)
		}
	}
	var out []unreadSpecFolder
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(name, ".") || slices.Contains(used, name) {
			continue
		}
		meant := nearSpecFolder(name, read)
		if meant == "" || sameFolder(filepath.Join(base, name), filepath.Join(base, meant)) {
			continue
		}
		specs := countSpecFiles(filepath.Join(base, name))
		if specs == 0 {
			continue
		}
		rel := filepath.ToSlash(filepath.Join(config.SourceBaseDir, name)) + "/"
		out = append(out, unreadSpecFolder{
			Path:    rel,
			Message: fmt.Sprintf("sync does not read this folder, so its %d spec file(s) reach no tool; did you mean %s/?", specs, meant),
		})
	}
	return out, nil
}

// nearSpecFolder returns the one folder in read that name is a single
// edit away from, ignoring case, or "" when none or several are.
func nearSpecFolder(name string, read []string) string {
	meant := ""
	for _, folder := range read {
		if !oneEditApart(strings.ToLower(name), strings.ToLower(folder)) {
			continue
		}
		if meant != "" {
			return ""
		}
		meant = folder
	}
	return meant
}

// oneEditApart reports whether a becomes b by at most one inserted,
// removed or replaced character.
func oneEditApart(a, b string) bool {
	x, y := []rune(a), []rune(b)
	if len(x) > len(y) {
		x, y = y, x
	}
	if len(y)-len(x) > 1 {
		return false
	}
	i := 0
	for i < len(x) && x[i] == y[i] {
		i++
	}
	if len(x) == len(y) {
		return i == len(x) || string(x[i+1:]) == string(y[i+1:])
	}
	return string(x[i:]) == string(y[i+1:])
}

// sameFolder reports whether two paths name one folder, as `Rules` and
// `rules` do where file names ignore case. Sync reads that folder.
func sameFolder(a, b string) bool {
	left, err := os.Stat(a)
	if err != nil {
		return false
	}
	right, err := os.Stat(b)
	return err == nil && os.SameFile(left, right)
}

// countSpecFiles counts the Markdown and YAML files under dir. The
// folder is not one sync reads, so a part of it that cannot be read is
// skipped, never an error.
func countSpecFiles(dir string) int {
	count := 0
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		switch strings.ToLower(filepath.Ext(d.Name())) {
		case ".md", ".yaml", ".yml":
			count++
		}
		return nil
	})
	return count
}

// noteUnreadSpecFolders prints one sync note per misnamed spec folder.
func noteUnreadSpecFolders(root string, cfg *config.Config) error {
	unread, err := unreadSpecFolders(root, cfg)
	if err != nil {
		return err
	}
	for _, u := range unread {
		adapters.NoteProject(u.Path + ": " + u.Message)
	}
	return nil
}

// lintUnreadSpecFolders reports each misnamed spec folder (LINT068,
// warning).
func lintUnreadSpecFolders(root string, cfg *config.Config) ([]lintFinding, error) {
	unread, err := unreadSpecFolders(root, cfg)
	if err != nil {
		return nil, err
	}
	out := make([]lintFinding, 0, len(unread))
	for _, u := range unread {
		out = append(out, lintFinding{Code: "LINT068", Severity: lintWarn, Path: u.Path, Message: u.Message})
	}
	return out, nil
}
