package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPacksApplyImport_SkipsOnlyUnchangedOwnedContent(t *testing.T) {
	makePackApplyFixture(t, true)
	const nativeMCP = ".mcp.json"
	const nativeSkill = ".claude/skills/guide"
	const importedMCP = ".agnostic-ai/mcps/library-demo.yaml"
	const importedOther = ".agnostic-ai/mcps/other.yaml"
	const importedSkill = ".agnostic-ai/skills/guide/SKILL.md"
	writeFile(t, nativeMCP, packApplyOtherServer)
	if runtime.GOOS != "windows" {
		asset := filepath.Join(packApplyFixtureSource, "skills", "guide", "references", "sample.txt")
		if err := os.Chmod(asset, 0o444); err != nil {
			t.Fatal(err)
		}
	}
	runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude")
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")

	var out string
	var err error
	preview := captureStdout(t, func() {
		out, err = runCLI(t, "import", "claude", "--dry-run", "--diff")
	})
	if err != nil {
		t.Fatalf("preview: %v\n%s%s", err, out, preview)
	}
	preview = filepath.ToSlash(preview)
	if strings.Contains(preview, importedMCP) || strings.Contains(preview, importedSkill) || !strings.Contains(preview, importedOther) {
		t.Errorf("unexpected ownership in preview:\n%s", preview)
	}
	mustNotExist(t, importedOther, importedMCP, importedSkill)

	out, err = runCLI(t, "import", "claude")
	if err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	if strings.Count(out, "import skipped entries still owned by applied pack") != 1 || !strings.Contains(out, "packs apply --remove "+packApplyFixtureName) {
		t.Errorf("expected one actionable pack note:\n%s", out)
	}
	mustNotExist(t, importedMCP, importedSkill)
	if got := readFile(t, importedOther); !strings.Contains(got, "fixture-other") {
		t.Errorf("unrelated server was not imported:\n%s", got)
	}

	native := readFile(t, nativeMCP)
	writeFile(t, nativeMCP, strings.Replace(native, "fixture-program", "edited-fixture", 1))
	writeFile(t, nativeSkill+"/added.md", "An unowned addition.\n")
	if out, err := runCLI(t, "import", "claude"); err != nil {
		t.Fatalf("import after native edits: %v\n%s", err, out)
	}
	if got := readFile(t, importedMCP); !strings.Contains(got, "edited-fixture") {
		t.Errorf("edited server was not imported:\n%s", got)
	}
	if got := readFile(t, ".agnostic-ai/skills/guide/added.md"); got != "An unowned addition.\n" {
		t.Errorf("added native asset imported as %q", got)
	}
}
