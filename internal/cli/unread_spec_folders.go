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
	"github.com/chemaclass/agnostic-ai/internal/suggest"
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
	var read []string
	for _, source := range []string{s.Agents, s.Skills, s.Rules, s.Hooks, s.MCPs, s.Commands, s.Settings, s.Reviews, s.Environments, s.Ignore} {
		// A source moved out of the base directory has no folder here
		// to mistype.
		if rel, err := filepath.Rel(config.SourceBaseDir, filepath.FromSlash(source)); err == nil && rel != "." && !strings.Contains(rel, string(filepath.Separator)) && !strings.HasPrefix(rel, "..") {
			read = append(read, rel)
		}
	}
	var out []unreadSpecFolder
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(name, ".") || slices.Contains(read, name) {
			continue
		}
		meant := suggest.Name(name, read)
		if meant == "" {
			continue
		}
		specs, err := countSpecFiles(filepath.Join(base, name))
		if err != nil {
			return nil, err
		}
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

// countSpecFiles counts the Markdown and YAML files under dir.
func countSpecFiles(dir string) (int, error) {
	count := 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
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
	return count, err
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
