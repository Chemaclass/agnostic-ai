//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func bigFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("a", projectfs.MaxFileBytes+1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func pipeAt(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	mkPipe(t, path)
}

// A pipe at a project file that is not a spec must not block the command
// that reads it for a hint, and one that reports an error names the file.
func TestClaudeImportsAgentsOnDisk_DoesNotWaitOnAPipe(t *testing.T) {
	testutil.TempCwd(t)
	pipeAt(t, "CLAUDE.md")
	returnsWithin(t, "claudeImportsAgentsOnDisk", func() {
		if claudeImportsAgentsOnDisk() {
			t.Error("a pipe is no companion file")
		}
	})
}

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

func TestMergedClaudeHookSpecs_DoesNotWaitOnASettingsPipe(t *testing.T) {
	testutil.TempCwd(t)
	cfg := &config.Config{Targets: []string{"claude"}}
	pipeAt(t, ".claude/settings.json")
	returnsWithin(t, "mergedClaudeHookSpecs", func() {
		if got := mergedClaudeHookSpecs(cfg, spec.Bundle{}); len(got) != 0 {
			t.Errorf("want none, got %v", got)
		}
	})
}

func TestEnsureManagedGitignore_RefusesAPipeAndAFileOverTheCap(t *testing.T) {
	root := t.TempDir()
	pipeAt(t, filepath.Join(root, ".gitignore"))
	returnsWithin(t, "ensureManagedGitignore", func() {
		if err := ensureManagedGitignore(root); err == nil || !strings.Contains(err.Error(), ".gitignore") {
			t.Errorf("want an error naming .gitignore, got %v", err)
		}
	})
	big := t.TempDir()
	bigFile(t, filepath.Join(big, ".gitignore"))
	if err := ensureManagedGitignore(big); err == nil || !strings.Contains(err.Error(), "8388608") {
		t.Errorf("want the cap in the error, got %v", err)
	}
}

func TestCollectPackagingIgnoreFindings_DoesNotWaitOnAPipe(t *testing.T) {
	testutil.TempCwd(t)
	pipeAt(t, ".npmignore")
	reports := []driftReport{{Current: []adapters.CapturedFile{{Path: "CLAUDE.md"}}}}
	returnsWithin(t, "collectPackagingIgnoreFindings", func() {
		found := collectPackagingIgnoreFindings(reports)
		if len(found) != 1 || !strings.Contains(found[0].Problem, ".npmignore") {
			t.Errorf("want one finding naming .npmignore, got %v", found)
		}
	})
}

func TestReadMemoryFile_RefusesAPipeAndAFileOverTheCap(t *testing.T) {
	dir := t.TempDir()
	pipe := filepath.Join(dir, "MEMORY.md")
	mkPipe(t, pipe)
	returnsWithin(t, "readMemoryFile", func() {
		if _, err := readMemoryFile(pipe); err == nil || !strings.Contains(err.Error(), pipe) {
			t.Errorf("want an error naming the file, got %v", err)
		}
	})
	big := filepath.Join(dir, "big.md")
	bigFile(t, big)
	if _, err := readMemoryFile(big); err == nil || !strings.Contains(err.Error(), "8388608") {
		t.Errorf("want the cap in the error, got %v", err)
	}
}

func TestScanUnmanagedConfig_DoesNotWaitOnAPipe(t *testing.T) {
	testutil.TempCwd(t)
	pipeAt(t, "CLAUDE.md")
	returnsWithin(t, "scanUnmanagedConfig", func() {
		_, _ = scanUnmanagedConfig(".", &config.Config{Targets: []string{"claude"}})
	})
}

func TestLintOverlaySizes_FlagsAnOverlayThatIsAPipe(t *testing.T) {
	testutil.TempCwd(t)
	pipeAt(t, ".agnostic-ai/overlays/claude.settings.json")
	issues := lintOverlaySizes(".")
	if len(issues) != 1 || !strings.Contains(issues[0].Message, "pipe") {
		t.Fatalf("want one issue that names the pipe, got %v", issues)
	}
}

// A generated output can hold a skill asset larger than the cap, so the
// drift reads take no limit.
func TestReadRegular_ReadsAFileOverTheCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.bin")
	bigFile(t, path)
	data, err := readRegular(path)
	if err != nil || len(data) != projectfs.MaxFileBytes+1 {
		t.Fatalf("want the whole file, got %d bytes, %v", len(data), err)
	}
	pipe := filepath.Join(t.TempDir(), "fifo")
	mkPipe(t, pipe)
	returnsWithin(t, "readRegular", func() {
		if _, err := readRegular(pipe); err == nil {
			t.Error("want a refusal for a pipe")
		}
	})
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

// A link to the null device turns a tool's file off, so it reads as empty.
func TestReadBoundedAndReadRegular_ReadALinkToTheNullDeviceAsEmpty(t *testing.T) {
	link := filepath.Join(t.TempDir(), "CLAUDE.md")
	if err := os.Symlink(os.DevNull, link); err != nil {
		t.Skip(err)
	}
	for name, read := range map[string]func(string) ([]byte, error){"readBounded": readBounded, "readRegular": readRegular} {
		if data, err := read(link); err != nil || len(data) != 0 {
			t.Errorf("%s: want an empty read, got %d bytes, %v", name, len(data), err)
		}
	}
}
