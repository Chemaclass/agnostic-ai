//go:build unix

package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const manifestLimitEnv = "AGNOSTIC_AI_MANIFEST_SIZE_LIMIT"

// TestManifestSizeLimitHelperProcess runs sync under a file size limit.
func TestManifestSizeLimitHelperProcess(t *testing.T) {
	limit := os.Getenv(manifestLimitEnv)
	if limit == "" {
		t.Skip("helper process")
	}
	n, err := strconv.ParseUint(limit, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	limitFileSize(t, n)
	silence(t)
	out, err := runCLI(t, "sync", "--gitignore=off", "--jobs=1")
	if err == nil || !strings.Contains(err.Error()+out, "outputs.lock") {
		t.Fatalf("sync under a %d byte limit: %v, want a failed manifest write\n%s", n, err, out)
	}
}

// A sync stopped by a file size limit keeps the whole previous manifest,
// so a later sync --keep-edits completes it instead of keeping the cut
// copy as a hand edit (#4272).
func TestSync_ManifestSurvivesAWriteThatFailsPartway(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	silence(t)
	captureLog(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\nsync:\n  output-manifest: true\n")
	for i := range 20 {
		writeFile(t, fmt.Sprintf(".agnostic-ai/rules/r%02d.md", i), fmt.Sprintf("---\ndescription: Rule %d\n---\nKeep %d.\n", i, i))
	}
	runSyncOK(t, "--gitignore=off")
	manifest := filepath.FromSlash(outputManifestPath)
	before, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, ".agnostic-ai/rules/r20.md", "---\ndescription: Rule 20\n---\nKeep 20.\n")

	cmd := exec.Command(os.Args[0], "-test.run=^TestManifestSizeLimitHelperProcess$")
	cmd.Env = append(os.Environ(), manifestLimitEnv+"="+strconv.Itoa(len(before)-32))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("helper: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(manifest); string(got) != string(before) {
		t.Fatalf("the failed sync left %d manifest bytes, want the previous %d", len(got), len(before))
	}

	runSyncOK(t, "--gitignore=off", "--keep-edits")

	after, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) <= len(before) || !strings.Contains(string(after), "r20.md") {
		t.Errorf("manifest after --keep-edits is not the complete update:\n%s", after)
	}
	sum, ok := ledgerEntry(readStateFile(".").OutputSums, outputManifestPath)
	if !ok || !adapters.MatchesSum(after, sum) {
		t.Errorf("ledger sum %q (listed %v) does not match the manifest on disk", sum, ok)
	}
}

// limitFileSize caps the size of files this process writes until the test
// ends, so the coverage data written at exit still fits.
func limitFileSize(t *testing.T, n uint64) {
	t.Helper()
	var prev syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &prev); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: n, Max: prev.Max}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &prev); err != nil {
			t.Error(err)
		}
	})
}
