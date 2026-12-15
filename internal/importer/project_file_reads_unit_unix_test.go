//go:build unix

package importer

import (
	"os"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestHandWrittenUncaptured_RefusesAPipeAndAFileOverTheCap(t *testing.T) {
	testutil.TempCwd(t)
	pipeAt(t, "CLAUDE.md")
	returnsWithin(t, "handWrittenUncaptured", func() {
		if _, err := handWrittenUncaptured("CLAUDE.md", "x"); err == nil || !strings.Contains(err.Error(), "CLAUDE.md") {
			t.Errorf("want an error naming CLAUDE.md, got %v", err)
		}
	})
	bigFile(t, "AGENTS.md")
	if _, err := handWrittenUncaptured("AGENTS.md", "x"); err == nil || !strings.Contains(err.Error(), "8388608") {
		t.Errorf("want the cap in the error, got %v", err)
	}
}

// `use` asks whether a tool's instructions file is the user's own before
// it syncs over it: a pipe there is nobody's text, and a file over the cap
// is, so it must not be synced over.
func TestHasOwnConfig_PipeIsNoConfigAndALargeFileIs(t *testing.T) {
	testutil.TempCwd(t)
	cfg := &config.Config{Targets: []string{"claude"}}
	pipeAt(t, "CLAUDE.md")
	returnsWithin(t, "hasOwnConfig", func() {
		if hasOwnConfig(cfg, "claude") {
			t.Error("a pipe is no config of the user's")
		}
	})
	if err := os.Remove("CLAUDE.md"); err != nil {
		t.Fatal(err)
	}
	bigFile(t, "CLAUDE.md")
	if !hasOwnConfig(cfg, "claude") {
		t.Error("a hand-written file over the cap is the user's own")
	}
}
