package config

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

// ClaudeConfigDirsKey is the home config key that lists the Claude Code
// config folders Conversations reads and sync --scope user writes.
const ClaudeConfigDirsKey = "claude-config-dirs"

// ClaudeConfigDirs lists Claude Code config folders as the person wrote
// them. A present but empty list is not nil.
type ClaudeConfigDirs []string

func (d *ClaudeConfigDirs) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.SequenceNode {
		return fmt.Errorf("%s must be a list of folders, such as [~/.claude, ~/.claude-personal]", ClaudeConfigDirsKey)
	}
	dirs := ClaudeConfigDirs{}
	for _, item := range n.Content {
		if item.Kind != yaml.ScalarNode || item.Tag != "!!str" {
			return fmt.Errorf("%s must list folders as text, such as ~/.claude-personal", ClaudeConfigDirsKey)
		}
		dirs = append(dirs, item.Value)
	}
	*d = dirs
	return nil
}

// Resolve returns the listed folders, each absolute, cleaned and
// listed once, with a leading ~/ read as home. It returns nil when the
// key is absent and an empty list when it lists none: both leave
// Conversations and sync --scope user on their one folder.
func (d ClaudeConfigDirs) Resolve(source, home string) ([]string, error) {
	if d == nil {
		return nil, nil
	}
	if err := d.Validate(source); err != nil {
		return nil, err
	}
	dirs := []string{}
	for _, dir := range d {
		path := dir
		if rest, ok := underHome(dir); ok {
			path = filepath.Join(home, rest)
		}
		if path = filepath.Clean(path); !slices.Contains(dirs, path) {
			dirs = append(dirs, path)
		}
	}
	return dirs, nil
}

// Validate reports a listed folder that is neither absolute nor
// under ~/.
func (d ClaudeConfigDirs) Validate(source string) error {
	for _, dir := range d {
		if _, home := underHome(dir); !home && !filepath.IsAbs(dir) {
			return errs.Coded(errs.CodeConfigDecode, "%s: %s must list absolute folders or folders under ~/, not %q", source, ClaudeConfigDirsKey, dir)
		}
	}
	return nil
}

// underHome cuts a leading ~/, or ~\ on Windows, from path.
func underHome(path string) (string, bool) {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return rest, true
	}
	if runtime.GOOS == "windows" {
		return strings.CutPrefix(path, `~\`)
	}
	return "", false
}
