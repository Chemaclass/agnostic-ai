package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// validate reads the instructions files and the overlays with the same
// cap sync does, so a file over it is an issue, not a silent skip.
func TestLintEntryPointFences_RefusesAnInstructionsFileOverTheCap(t *testing.T) {
	for _, rel := range []string{".agnostic-ai/AGNOSTIC_AI.md", ".agnostic-ai/local/AGNOSTIC_AI.md"} {
		t.Run(rel, func(t *testing.T) {
			testutil.TempCwd(t)
			if err := os.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(rel, []byte(strings.Repeat("a", projectfs.MaxFileBytes+1)), 0o644); err != nil {
				t.Fatal(err)
			}
			issues := lintEntryPointFences(".", &config.Config{})
			if len(issues) != 1 || issues[0].Path != rel || !strings.Contains(issues[0].Message, "8388609") || !strings.Contains(issues[0].Message, "8388608") {
				t.Fatalf("want one issue naming %s, its size and the cap, got %v", rel, issues)
			}
		})
	}
}

func TestLintOverlaySizes_FlagsAnOverlayOverTheCap(t *testing.T) {
	testutil.TempCwd(t)
	dir := filepath.Join(".agnostic-ai", "overlays")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	big := filepath.Join(dir, "claude.settings.json")
	if err := os.WriteFile(big, []byte(strings.Repeat("a", projectfs.MaxFileBytes+1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "small.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	issues := lintOverlaySizes(".")
	if len(issues) != 1 || filepath.ToSlash(issues[0].Path) != filepath.ToSlash(big) || !strings.Contains(issues[0].Message, "8388608") {
		t.Fatalf("want one issue for the big overlay, got %v", issues)
	}
}

// sync reads only the overlays a target names, and follows a link to
// one: validate flags the same set, not a dot file or an unknown name.
func TestLintOverlaySizes_FlagsWhatSyncReads(t *testing.T) {
	testutil.TempCwd(t)
	dir := filepath.Join(".agnostic-ai", "overlays")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	big := []byte(strings.Repeat("a", projectfs.MaxFileBytes+1))
	for _, name := range []string{".hidden.json", "README.md", "unknown.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), big, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(target, big, 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, target, filepath.Join(dir, "claude.settings.json"))
	issues := lintOverlaySizes(".")
	if len(issues) != 1 || !strings.HasSuffix(filepath.ToSlash(issues[0].Path), "overlays/claude.settings.json") {
		t.Fatalf("want one issue, for the linked claude overlay, got %v", issues)
	}
}

func TestUserInstructionLayers_RefusesAFileOverTheCap(t *testing.T) {
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "AGNOSTIC_AI.md"), []byte(strings.Repeat("a", projectfs.MaxFileBytes+1)), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := userInstructionLayers(source, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "8388608") || !strings.Contains(err.Error(), filepath.Join(source, "AGNOSTIC_AI.md")) {
		t.Fatalf("want a refusal naming the file and the cap, got %v", err)
	}
}

func TestReadUserConfig_RefusesAFileOverTheCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agnostic-ai.yaml")
	if err := os.WriteFile(path, []byte("# "+strings.Repeat("a", projectfs.MaxFileBytes)), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := readUserConfig(path)
	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "8388608") {
		t.Fatalf("want a refusal naming the file and the cap, got %v", err)
	}
}
