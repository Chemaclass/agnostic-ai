package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// authoritySource is what serve reads: a project, entered
// so that paths read as sync reads them, or the user-level
// configuration.
type authoritySource struct {
	output       runOutput
	requirements requirementOptions
	root         string
	userLevel    bool
	// close returns to the directory the command started in.
	close func()
}

// openAuthoritySource enters dir for a project, since sync and the
// generated files it compares name paths from the project root.
func openAuthoritySource(dir string, userLevel bool) (*authoritySource, error) {
	return openAuthoritySourceWithRequirements(dir, userLevel, requirementOptions{})
}

func openAuthoritySourceWithRequirements(dir string, userLevel bool, options requirementOptions, outputs ...runOutput) (*authoritySource, error) {
	if userLevel {
		root, err := userSourceRoot(os.Getenv)
		if err != nil {
			return nil, err
		}
		return &authoritySource{root: root, userLevel: true, output: selectOutput(outputs), requirements: options, close: func() {}}, nil
	}
	src := &authoritySource{root: ".", output: selectOutput(outputs), requirements: options, close: func() {}}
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

// checkProjectDirFlag checks an explicit nonempty --dir in PreRunE, so
// a missing folder fails before the guided upgrade can ask anything.
// An empty one means the working directory.
func checkProjectDirFlag(cmd *cobra.Command, dir string) error {
	if !cmd.Flags().Changed("dir") || dir == "" {
		return nil
	}
	return checkDirFlag(dir)
}

// checkDirFlag names a missing folder or a file given to --dir once,
// instead of the chdir or stat error, which repeats the path. Any other
// error is left to the caller's own use of dir.
func checkDirFlag(dir string) error {
	info, err := os.Stat(dir)
	return dirFlagError(dir, info, err)
}

// dirFlagError words the stat result of the folder --dir names, with dir
// as typed, and gives it the flag error code. It returns nil for a
// folder and for an error other than a missing path or a path that is
// no folder, such as a permission error.
func dirFlagError(dir string, info fs.FileInfo, err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return flagPathError(err, "--dir "+term.Printable(dir)+": no such directory")
	case errors.Is(err, syscall.ENOTDIR):
		return flagPathError(err, "--dir "+term.Printable(dir)+": not a directory")
	case err == nil && !info.IsDir():
		return flagPathError(syscall.ENOTDIR, "--dir "+term.Printable(dir)+": not a directory")
	}
	return nil
}

// flagPathError is a flag value naming a path that is missing or no
// folder: msg with the flag error code, and cause underneath for
// errors.Is.
func flagPathError(cause error, msg string) error {
	return errs.Coded(errs.CodeFlagConflict, "%w", &wordedError{err: cause, msg: msg})
}

// load reads the configuration and specs. The user configuration has
// no project config: its targets come from the home config, or are
// every target sync --scope user writes.
func (s *authoritySource) load() (*config.Config, spec.Bundle, error) {
	if !s.userLevel {
		return loadProjectWithRequirements(s.root, s.requirements, s.output.OrDefault(defaultOutput))
	}
	scope, err := loadCheckScopeWithRequirements(true, s.requirements, s.output.OrDefault(defaultOutput))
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
