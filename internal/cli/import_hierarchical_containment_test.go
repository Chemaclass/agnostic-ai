package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// hierarchicalGeminiWithOutsideLink builds a project whose sub/GEMINI.md
// links outside it and whose in/GEMINI.md links to the root copy.
func hierarchicalGeminiWithOutsideLink(t *testing.T) string {
	t.Helper()
	secret := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(secret, []byte("token=abc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "GEMINI.md"), []byte("# root\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"sub", "in"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(secret, filepath.Join(root, "sub", "GEMINI.md")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if err := os.Symlink(filepath.Join("..", "GEMINI.md"), filepath.Join(root, "in", "GEMINI.md")); err != nil {
		t.Fatal(err)
	}
	return root
}

// rulesHolding reports whether any rule written to dir holds substr.
func rulesHolding(t *testing.T, dir, substr string) bool {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), substr) {
			return true
		}
	}
	return false
}

// A nested main file that links outside the project stops the walk,
// named or under `import all`, before any rule holds its text (#4566).
func TestImportGeminiRules_StopsOnALinkOutsideTheProject(t *testing.T) {
	for _, all := range []bool{true, false} {
		root := hierarchicalGeminiWithOutsideLink(t)
		if all {
			importAllSkippedEntryFiles = map[string]bool{}
			t.Cleanup(func() { importAllSkippedEntryFiles = nil })
		}
		silence(t)

		dst := t.TempDir()
		_, err := importGeminiRules(root, dst, config.Sources{})
		if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok {
			t.Fatalf("import all %v: want a link refusal, got %v", all, err)
		}
		if rulesHolding(t, dst, "token=abc") {
			t.Errorf("import all %v: a rule holds the outside text", all)
		}
		importAllSkippedEntryFiles = nil
	}
}
