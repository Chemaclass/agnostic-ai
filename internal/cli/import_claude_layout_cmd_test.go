package cli

import (
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

func movedClaudeConfig(dir string) *config.Config {
	return &config.Config{Outputs: map[string]config.Output{"claude": {Dir: dir}}}
}

// doctor has to report an unmanaged file under the moved commands
// directory, not just under the default one.
func TestFindUnmanagedConfig_FollowsTheMovedClaudeDir(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "vendor", ".claude", "commands", "hand.md"), "hand written\n")

	got, err := findUnmanagedConfig(root, movedClaudeConfig("vendor/.claude"))
	if err != nil {
		t.Fatalf("findUnmanagedConfig: %v", err)
	}
	var found bool
	for _, f := range got {
		if f.Path == "vendor/.claude/commands/hand.md" && f.Target == "claude" {
			found = true
		}
	}
	if !found {
		t.Errorf("unmanaged file under the moved dir went unreported; got %+v", got)
	}
}
