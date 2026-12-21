package config

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

const (
	stuckShellAfterKey  = "conversations.stuckShellAfter"
	claudeConfigDirsKey = "conversations.claudeConfigDirs"
)

type ConversationsConfig struct {
	StuckShellAfter  *ShellDuration   `yaml:"stuckShellAfter,omitempty" json:"stuckShellAfter,omitempty" jsonschema_description:"How long a Claude Code background shell can run before Conversations offers to stop it. Use a duration like 45m or 1h30m. Default 30m. Use 0 to disable. Home config only."`
	ClaudeConfigDirs ClaudeConfigDirs `yaml:"claudeConfigDirs,omitempty" json:"claudeConfigDirs,omitempty" jsonschema_description:"The Claude Code config folders whose sessions Conversations lists, one per account, such as ~/.claude and ~/.claude-personal for a second account started with CLAUDE_CONFIG_DIR. Each is an absolute path or starts with ~/. Sessions of a folder other than ~/.claude resume with CLAUDE_CONFIG_DIR set to it. Default: CLAUDE_CONFIG_DIR, or ~/.claude. The list in the local file replaces the shared one. Home config only."`
}

type ShellDuration string

func (d *ShellDuration) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode || (n.Tag != "!!str" && n.Tag != "!!int") {
		return fmt.Errorf("%s must be a duration such as 30m, or 0 to disable", stuckShellAfterKey)
	}
	*d = ShellDuration(n.Value)
	return nil
}

func (c ConversationsConfig) ShellThreshold(source string) (*time.Duration, error) {
	if c.StuckShellAfter == nil {
		return nil, nil
	}
	duration, err := time.ParseDuration(string(*c.StuckShellAfter))
	if err != nil || duration < 0 {
		return nil, errs.Coded(errs.CodeConfigDecode, "%s: %s must be a nonnegative duration such as 30m, or 0 to disable", source, stuckShellAfterKey)
	}
	return &duration, nil
}

// ClaudeConfigDirs lists Claude Code config folders as the person wrote
// them. A present but empty list is not nil.
type ClaudeConfigDirs []string

func (d *ClaudeConfigDirs) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.SequenceNode {
		return fmt.Errorf("%s must be a list of folders, such as [~/.claude, ~/.claude-personal]", claudeConfigDirsKey)
	}
	dirs := ClaudeConfigDirs{}
	for _, item := range n.Content {
		if item.Kind != yaml.ScalarNode || item.Tag != "!!str" {
			return fmt.Errorf("%s must list folders as text, such as ~/.claude-personal", claudeConfigDirsKey)
		}
		dirs = append(dirs, item.Value)
	}
	*d = dirs
	return nil
}

// ClaudeDirs returns the listed folders, each absolute, cleaned and
// listed once, with a leading ~/ read as home. It returns nil when the
// key is absent and an empty list when it lists none: both leave the
// scan on its one folder.
func (c ConversationsConfig) ClaudeDirs(source, home string) ([]string, error) {
	if c.ClaudeConfigDirs == nil {
		return nil, nil
	}
	if err := c.CheckClaudeDirs(source); err != nil {
		return nil, err
	}
	dirs := []string{}
	for _, dir := range c.ClaudeConfigDirs {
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

// CheckClaudeDirs reports a listed folder that is neither absolute nor
// under ~/.
func (c ConversationsConfig) CheckClaudeDirs(source string) error {
	for _, dir := range c.ClaudeConfigDirs {
		if _, home := underHome(dir); !home && !filepath.IsAbs(dir) {
			return errs.Coded(errs.CodeConfigDecode, "%s: %s must list absolute folders or folders under ~/, not %q", source, claudeConfigDirsKey, dir)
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
