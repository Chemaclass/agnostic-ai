package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Qwen Code and Grok import keep their native hook blocks under x-qwen and
// x-grok as written, so the fail-closed key sync wrote survives a round trip.
func TestImport_QwenOnFailureBlockSurvivesRoundTrip(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [qwen]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/hooks/guard.yaml"), "name: guard\nevent: PreToolUse\ncommand: ./guard.sh\nfailClosed: true\n")
	native := filepath.Join(dir, ".qwen/settings.json")
	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	if got := readFile(t, native); !strings.Contains(got, `"onFailure": "block"`) {
		t.Fatalf("sync did not write onFailure:\n%s", got)
	}
	if err := os.Remove(filepath.Join(dir, ".agnostic-ai/hooks/guard.yaml")); err != nil {
		t.Fatal(err)
	}
	if out, err := runCLI(t, "import", "qwen"); err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	for _, args := range [][]string{{"sync"}, {"sync", "--check"}} {
		if out, err := runCLI(t, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	if got := readFile(t, native); !strings.Contains(got, `"onFailure": "block"`) {
		t.Errorf("onFailure lost after import and sync:\n%s", got)
	}
}

func TestImport_GrokFailClosedSurvivesRoundTrip(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [grok]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/hooks/guard.yaml"), "name: guard\nevent: PreToolUse\ncommand: ./guard.sh\nfailClosed: true\n")
	native := filepath.Join(dir, ".grok/hooks/guard.json")
	execCLI(t, "sync", "-t", "grok")
	if got := readFile(t, native); !strings.Contains(got, `"failClosed": true`) {
		t.Fatalf("sync did not write failClosed:\n%s", got)
	}
	if err := os.Remove(filepath.Join(dir, ".agnostic-ai/hooks/guard.yaml")); err != nil {
		t.Fatal(err)
	}
	execCLI(t, "import", "grok")
	execCLI(t, "sync", "-t", "grok")
	if got := readFile(t, native); !strings.Contains(got, `"failClosed": true`) {
		t.Errorf("failClosed lost after import and sync:\n%s", got)
	}
	execCLI(t, "sync", "--check")
}
