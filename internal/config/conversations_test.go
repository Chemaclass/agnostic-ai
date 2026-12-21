package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

func TestLoad_NamesARelativeClaudeConfigFolder(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ConfigFileName)
	if err := os.WriteFile(path, []byte("version: 1\nconversations:\n  claudeConfigDirs: [~/.claude, .claude-personal]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := Load(root)

	if errs.CodeOf(err) != errs.CodeConfigDecode || !strings.Contains(err.Error(), "conversations.claudeConfigDirs") || !strings.Contains(err.Error(), ".claude-personal") {
		t.Errorf("load = %v; want a config decode error naming the key and the entry", err)
	}
}

func TestLoad_AcceptsClaudeConfigFoldersUnderHomeOrAbsolute(t *testing.T) {
	root := t.TempDir()
	listed := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(filepath.Join(root, ConfigFileName), []byte("version: 1\nconversations:\n  claudeConfigDirs: [~/.claude, "+listed+"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Load(root); err != nil {
		t.Errorf("load = %v", err)
	}
}
