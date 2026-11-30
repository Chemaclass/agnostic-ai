package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// authoritySource is what serve reads: a project, entered
// so that paths read as sync reads them, or the user-level
// configuration.
type authoritySource struct {
	output    runOutput
	root      string
	userLevel bool
	// close returns to the directory the command started in.
	close func()
}

// openAuthoritySource enters dir for a project, since sync and the
// generated files it compares name paths from the project root.
func openAuthoritySource(dir string, userLevel bool, outputs ...runOutput) (*authoritySource, error) {
	if userLevel {
		root, err := userSourceRoot()
		if err != nil {
			return nil, err
		}
		return &authoritySource{root: root, userLevel: true, output: selectOutput(outputs), close: func() {}}, nil
	}
	src := &authoritySource{root: ".", output: selectOutput(outputs), close: func() {}}
	if dir == "" || filepath.Clean(dir) == "." {
		return src, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("resolve working directory: %w", err)
	}
	if err := checkDirFlag(dir); err != nil {
		return nil, err
	}
	if err := os.Chdir(dir); err != nil {
		return nil, fmt.Errorf("enter %s: %w", dir, err)
	}
	src.close = func() { _ = os.Chdir(cwd) }
	return src, nil
}

// checkDirFlag names a missing folder or a file given to --dir once,
// instead of the chdir or stat error, which repeats the path. Any other
// error is left to the caller's own use of dir.
func checkDirFlag(dir string) error {
	info, err := os.Stat(dir)
	return dirFlagError(dir, info, err)
}

// dirFlagError words the stat result of the folder --dir names, with dir
// as typed. It returns nil for a folder and for an error other than a
// missing path.
func dirFlagError(dir string, info fs.FileInfo, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return &wordedError{err: err, msg: "--dir " + printableArg(dir) + ": no such directory"}
	} else if err == nil && !info.IsDir() {
		return &wordedError{err: syscall.ENOTDIR, msg: "--dir " + printableArg(dir) + ": not a directory"}
	}
	return nil
}

// load reads the configuration and specs. The user configuration has
// no project config: its targets come from the home config, or are
// every target sync --scope user writes.
func (s *authoritySource) load() (*config.Config, spec.Bundle, error) {
	if !s.userLevel {
		return loadProject(s.root, s.output.orDefault())
	}
	scope, err := loadCheckScope(true, s.output.orDefault())
	if err != nil {
		return nil, spec.Bundle{}, err
	}
	return &config.Config{Targets: scope.targets}, scope.bundle, nil
}

// configFiles lists the config files the source reads, relative to its
// root.
func (s *authoritySource) configFiles() []string {
	var out []string
	if s.userLevel {
		for _, path := range userConfigPaths(s.root) {
			if _, err := os.Stat(path); err == nil {
				if rel, err := filepath.Rel(s.root, path); err == nil {
					out = append(out, filepath.ToSlash(rel))
				}
			}
		}
		return out
	}
	if path, _, err := config.ResolveConfigPath(s.root); err == nil {
		out = append(out, filepath.Base(path))
	}
	if _, err := os.Stat(filepath.Join(s.root, config.LocalOverrideFileName)); err == nil {
		out = append(out, config.LocalOverrideFileName)
	}
	return out
}
