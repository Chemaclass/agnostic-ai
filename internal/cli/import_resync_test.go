package cli

import (
	"strings"
	"testing"
)

// After a sync, importing a tool whose files nobody edited changes no
// spec, and the dry run must say what the real run does.
func TestImport_AfterSyncDryRunAgreesWithTheRealRun(t *testing.T) {
	isolateGit(t)
	dir := nativeImportProject(t, "claude, cursor, codex")
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, cursor, codex]\nbuiltins: [handoff]\ngitignore:\n  enabled: true\n")
	git(t, dir, "init", "-q")
	run := func(args ...string) {
		t.Helper()
		if _, _, err := importOutput(t, args...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	run("import", "all")
	run("sync")
	before := snapshotProject(t, dir)

	out, _, err := importOutput(t, "import", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "no spec changed") || strings.Contains(out, "next steps:") {
		t.Errorf("a re-import that changed no spec must say so:\n%s", out)
	}

	out, _, err = importOutput(t, "import", "codex", "--dry-run", "--diff")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "0 changed") {
		t.Errorf("the preview predicts a change the real run does not make:\n%s", out)
	}
	if strings.Contains(out, "skipped") {
		t.Errorf("a rule sync wrote into AGENTS.md is not content to merge by hand:\n%s", out)
	}

	out, _, err = importOutput(t, "import", "all", "--dry-run", "--diff")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "! conflict") || !strings.Contains(out, "0 changed") {
		t.Errorf("the preview of import all reports a conflict on a clean round trip:\n%s", out)
	}

	run("import", "codex")
	after := snapshotProject(t, dir)
	for path, want := range before {
		if strings.HasPrefix(path, ".agnostic-ai/") && !strings.Contains(path, ".sync-state") && !strings.Contains(path, ".command-lock") && after[path] != want {
			t.Errorf("the real import changed %s", path)
		}
	}
}

// An AGENTS.md section edited in the tool still gets the warning: the
// rule spec is kept and the edit needs a hand merge.
func TestImportCodex_EditedGeneratedAgentsFileStillWarns(t *testing.T) {
	isolateGit(t)
	dir := nativeImportProject(t, "claude, cursor, codex")
	git(t, dir, "init", "-q")
	for _, args := range [][]string{{"import", "all"}, {"sync"}} {
		if _, _, err := importOutput(t, args...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	writeFile(t, "AGENTS.md", strings.Replace(readFile(t, "AGENTS.md"), "Rule x body.", "Rule x body, edited in Codex.", 1))

	out, _, err := importOutput(t, "import", "codex")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "skipped") {
		t.Errorf("an edit import does not take must be reported:\n%s", out)
	}
}
