package emit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestSyncReaders_RefuseAFileOverTheCap(t *testing.T) {
	big := strings.Repeat("a", projectfs.MaxFileBytes+1)
	cases := map[string]struct {
		rel  string
		read func(rel string) error
	}{
		"instructions": {".agnostic-ai/AGNOSTIC_AI.md", func(rel string) error {
			_, err := ReadInstructionsFile(".", rel)
			return err
		}},
		"overlay": {".agnostic-ai/overlays/claude.settings.json", func(rel string) error {
			_, err := ReadOverlay(rel)
			return err
		}},
		"named file": {"extra/settings.json", func(rel string) error {
			_, err := ReadNamedFile(rel)
			return err
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			if err := os.MkdirAll(filepath.Dir(c.rel), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(c.rel, []byte(big), 0o644); err != nil {
				t.Fatal(err)
			}
			err := c.read(c.rel)
			// The error names the file as the reader got it, or as the
			// system spells it once cleaned.
			named := err != nil && (strings.Contains(err.Error(), c.rel) || strings.Contains(err.Error(), filepath.FromSlash(c.rel)))
			if !named || !strings.Contains(err.Error(), "8388608") {
				t.Fatalf("want a refusal naming %s and the cap, got %v", c.rel, err)
			}
		})
	}
}

func TestReadHookCandidate_RefusesAScriptOverTheCap(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "h.sh")
	if err := os.WriteFile(script, []byte(strings.Repeat("a", projectfs.MaxFileBytes+1)), 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, _, err := readHookCandidate(script, script, []string{dir})
	if err == nil || strings.Count(err.Error(), script) != 1 || !strings.Contains(err.Error(), "8388608") {
		t.Fatalf("want a refusal naming the script and the cap, got %v", err)
	}
}
