package emit

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/gitexclude"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// ExcludeFromGit adds pattern to the repository's info/exclude, the
// personal ignore list Git never commits, unless a line already holds it.
// It does nothing outside a Git checkout.
func ExcludeFromGit(pattern string) error {
	return ExcludeFromGitWithWriter(pattern, atomicfile.Writer{})
}

func ExcludeFromGitWithWriter(pattern string, writer atomicfile.Writer) error {
	return (*Session)(nil).excludeFromGit(pattern, writer)
}

func (s *Session) ExcludeFromGit(pattern string) error {
	return s.excludeFromGit(pattern, s.ProjectFileAccess().Writer)
}

func (s *Session) excludeFromGit(pattern string, writer atomicfile.Writer) error {
	path, ok := s.gitExcludePath()
	if !ok {
		return nil
	}
	edit := func(content string) string {
		updated, _ := WithGitExclusion([]byte(content), pattern)
		return string(updated)
	}
	if SkipsWriteOutside(path) {
		if err := gitexclude.CheckUpdate(path, edit); err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if _, changed := WithGitExclusion(data, pattern); changed {
			NoteSkippedWrite(SkippedWrite{Path: path, Pattern: pattern})
		}
		return nil
	}
	return gitexclude.UpdateWithWriter(path, edit, writer)
}

// WithGitExclusion returns info/exclude content holding pattern, and
// whether that differs from data.
func WithGitExclusion(data []byte, pattern string) ([]byte, bool) {
	text := string(data)
	if slices.Contains(strings.Split(text, "\n"), pattern) {
		return data, false
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return []byte(text + pattern + "\n"), true
}

// GitExcludePath finds info/exclude in the common Git directory of the
// checkout holding the working directory, so a linked worktree shares
// its main checkout's list.
func GitExcludePath() (string, bool) {
	return (*Session)(nil).gitExcludePath()
}

func (s *Session) gitExcludePath() (string, bool) {
	// A preview copy has no .git; the project's checkout holds the file.
	dir, err := s.ProjectAbs(".")
	if err != nil {
		return "", false
	}
	return GitExcludePathIn(dir)
}

// GitExcludePathIn is GitExcludePath for the checkout holding dir.
func GitExcludePathIn(dir string) (string, bool) {
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			_, common, ok := projectfs.GitDirs(dir)
			if !ok {
				return "", false
			}
			return filepath.Join(common, "info", "exclude"), true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}
