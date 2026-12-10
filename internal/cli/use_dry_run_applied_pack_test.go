package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The preview copy adds owner-write to every file, so a dry run decides
// whether an applied pack still owns a read-only skill asset from the
// project's mode, as the real run does.
func TestUseDryRun_ReadOnlyPackAssetsKeepSyncDeferred(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no read-only mode bits to keep")
	}
	makePackApplyFixture(t, true)
	skill := filepath.Join(packApplyFixtureSource, "skills", "guide")
	for _, asset := range []string{filepath.Join(skill, "SKILL.md"), filepath.Join(skill, "references", "sample.txt")} {
		if err := os.Chmod(asset, 0o444); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, ".mcp.json", packApplyOtherServer)
	runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude")
	writeFile(t, ".mcp.json", packApplyOtherServer)

	var out string
	var err error
	preview := captureStdout(t, func() {
		out, err = runCLI(t, "use", "claude", "--dry-run")
	})
	if err != nil {
		t.Fatalf("use --dry-run: %v\n%s%s", err, out, preview)
	}
	if !strings.Contains(out+preview, "Sync deferred") {
		t.Errorf("the read-only skill assets must still count as the pack's:\n%s%s", out, preview)
	}
}
