package cli

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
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
func unreadSpecFolders(root string, cfg *config.Config) []unreadSpecFolder {
	if cfg == nil {
		return nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	base := filepath.Join(absRoot, config.SourceBaseDir)
	// This check is advice about folders sync does not read, so a base
	// folder that cannot be listed ends it. The loader reports real errors.
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	s := cfg.Sources
	// read maps each spec folder directly under the base directory, the
	// names a mistyped folder is compared with, to the one file extension
	// its loader takes. used holds every folder there that a source lives
	// in, at any depth: sync reads those.
	read := map[string]string{}
	var used []string
	for _, source := range []struct{ path, ext string }{
		{s.Agents, ".md"}, {s.Skills, ".md"}, {s.Rules, ".md"}, {s.Hooks, ".yaml"}, {s.MCPs, ".yaml"},
		{s.Commands, ".md"}, {s.Settings, ".yaml"}, {s.Reviews, ".md"}, {s.Environments, ".yaml"}, {s.Ignore, ".md"},
	} {
		if source.path == "" {
			continue
		}
		resolved := config.ResolveSourcePath(absRoot, filepath.FromSlash(source.path))
		rel, err := filepath.Rel(base, resolved)
		if err != nil {
			continue
		}
		if rel == "." {
			// A source rooted at the base folder reads every folder in it.
			return nil
		}
		if !filealias.RelativePathBelow(rel) {
			if _, below := filealias.PathBelow(resolved, base); below {
				// So does a source rooted above it.
				return nil
			}
			continue
		}
		first, _, nested := strings.Cut(rel, string(filepath.Separator))
		used = append(used, first)
		if !nested {
			read[first] = source.ext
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
		specs := countSpecFiles(filepath.Join(base, name), read[meant])
		if specs == 0 {
			continue
		}
		rel := filepath.ToSlash(filepath.Join(config.SourceBaseDir, name)) + "/"
		out = append(out, unreadSpecFolder{
			Path:    rel,
			Message: fmt.Sprintf("sync does not read this folder, so its %d spec file(s) reach no tool; did you mean %s/?", specs, meant),
		})
	}
	return out
}

// nearSpecFolder returns the one folder in read that name is a single
// edit away from, ignoring case, or "" when none or several are.
func nearSpecFolder(name string, read map[string]string) string {
	meant := ""
	for folder := range read {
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

// countSpecFiles counts the files under dir with the extension the
// loader of the folder it should be takes, so the rename the finding
// offers makes each counted file load. The folder is not one sync reads,
// so a part of it that cannot be read is skipped, never an error.
func countSpecFiles(dir, ext string) int {
	count := 0
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() && filepath.Ext(d.Name()) == ext {
			count++
		}
		return nil
	})
	return count
}

// noteUnreadSpecFolders prints one sync note per misnamed spec folder.
func noteUnreadSpecFolders(root string, cfg *config.Config, outputs ...runOutput) {
	for _, u := range unreadSpecFolders(root, cfg) {
		selectOutput(outputs).Notes.Project(u.Path + ": " + u.Message)
	}
}

// lintUnreadSpecFolders reports each misnamed spec folder (LINT068,
// warning).
func lintUnreadSpecFolders(root string, cfg *config.Config) []lintFinding {
	var out []lintFinding
	for _, u := range unreadSpecFolders(root, cfg) {
		out = append(out, lintFinding{Code: "LINT068", Severity: lintWarn, Path: u.Path, Message: u.Message})
	}
	return out
}
