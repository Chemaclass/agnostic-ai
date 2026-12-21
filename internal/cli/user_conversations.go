package cli

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
)

func loadUserConversations(source string) (*time.Duration, error) {
	var threshold *time.Duration
	err := eachUserConversations(source, func(path string, layer struct {
		StuckShellAfter *config.ShellDuration `yaml:"stuckShellAfter"`
	}) error {
		after, err := config.ConversationsConfig{StuckShellAfter: layer.StuckShellAfter}.ShellThreshold(path)
		if after != nil {
			threshold = after
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return threshold, nil
}

// loadUserClaudeDirs reads claude-config-dirs of the home config, with a
// leading ~/ read as home. A list in the local file replaces the shared
// one. nil means neither file sets it.
func loadUserClaudeDirs(source, home string) ([]string, error) {
	var dirs []string
	for _, path := range userConfigPaths(source) {
		doc, err := readUserConfig(path)
		if err != nil {
			return nil, err
		}
		node, ok := doc[config.ClaudeConfigDirsKey]
		if !ok {
			continue
		}
		var listed config.ClaudeConfigDirs
		if err := node.Decode(&listed); err != nil {
			return nil, errs.Coded(errs.CodeConfigDecode, "parse %s: %w", path, err)
		}
		resolved, err := listed.Resolve(path, home)
		if err != nil {
			return nil, err
		}
		if resolved != nil {
			dirs = resolved
		}
	}
	return dirs, nil
}

// eachUserConversations hands visit the conversations settings of each
// home config file that has them, the shared file first, decoded into
// layer. Each caller decodes its own setting, so a malformed one leaves
// the others readable.
func eachUserConversations[Layer any](source string, visit func(path string, layer Layer) error) error {
	for _, path := range userConfigPaths(source) {
		doc, err := readUserConfig(path)
		if err != nil {
			return err
		}
		node, ok := doc["conversations"]
		if !ok {
			continue
		}
		var layer Layer
		if err := node.Decode(&layer); err != nil {
			return errs.Coded(errs.CodeConfigDecode, "parse %s: conversations: %w", path, err)
		}
		if err := visit(path, layer); err != nil {
			return err
		}
	}
	return nil
}

func servedShellThreshold(warn io.Writer) *time.Duration {
	source, err := userSourceRoot(os.Getenv)
	if err == nil {
		var threshold *time.Duration
		threshold, err = loadUserConversations(source)
		if err == nil {
			return threshold
		}
	}
	_, _ = fmt.Fprintf(warn, "warning: %v; disabling the stuck shell warning and stop action\n", err)
	return new(time.Duration)
}

// servedClaudeDirs is the list of Claude Code config folders a server or
// command scans. An invalid list is reported to warn and leaves the scan
// on its one folder, as without the key.
func servedClaudeDirs(warn io.Writer) []string {
	source, err := userSourceRoot(os.Getenv)
	if err == nil {
		var home string
		// The scan's own home, which names Claude Code's default folder.
		if home, err = os.UserHomeDir(); err == nil {
			var dirs []string
			if dirs, err = loadUserClaudeDirs(source, home); err == nil {
				return dirs
			}
		}
	}
	_, _ = fmt.Fprintf(warn, "warning: %v; listing the sessions of one Claude Code config folder: $CLAUDE_CONFIG_DIR, or ~/.claude\n", err)
	return nil
}
