package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func seedClosingTargetProject(t *testing.T, targets string) {
	t.Helper()
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	dir := testutil.TempCwd(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+targets+"]\ngitignore:\n  enabled: false\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "AGNOSTIC_AI.md"), "Root\n")
	silence(t)
}

func TestLintAndDoctor_WarnOnAClosingTarget(t *testing.T) {
	for _, command := range []string{"lint", "doctor"} {
		t.Run(command, func(t *testing.T) {
			seedClosingTargetProject(t, "codex, jules")

			out, _ := runCLI(t, command)

			if n := strings.Count(out, "Google closes Jules on December 31, 2026"); n != 1 {
				t.Fatalf("want one closing warning, got %d:\n%s", n, out)
			}
			for _, want := range []string{"LINT075", "agnostic-ai.yaml", "remove jules from targets"} {
				if !strings.Contains(out, want) {
					t.Errorf("%s lacks %q:\n%s", command, want, out)
				}
			}
		})
	}
}

func TestLint_ClosingTargetNamesTheLocalFile(t *testing.T) {
	seedClosingTargetProject(t, "codex")
	writeFile(t, "agnostic-ai.local.yaml", "targets: [jules]\n")

	out, _ := runCLI(t, "lint")

	lines := findingLines(out, "LINT075")
	if len(lines) != 1 || !strings.Contains(lines[0], "agnostic-ai.local.yaml") {
		t.Errorf("want one LINT075 line naming the local file:\n%s", out)
	}
}

func TestLint_NoClosingWarningForOtherTargets(t *testing.T) {
	seedClosingTargetProject(t, "codex, claude")

	out, _ := runCLI(t, "lint")

	if strings.Contains(out, "LINT075") {
		t.Errorf("unexpected LINT075:\n%s", out)
	}
}

func TestSync_NotesAClosingTargetAndStillWritesIt(t *testing.T) {
	seedClosingTargetProject(t, "jules")
	notes := new(bytes.Buffer)

	if err := runSyncOnce(".", nil, false, false, "off", 1, runOutputWithNotes(notes)); err != nil {
		t.Fatal(err)
	}

	if n := strings.Count(notes.String(), "Google closes Jules on December 31, 2026"); n != 1 {
		t.Errorf("want one closing note, got %d:\n%s", n, notes)
	}
	if _, err := os.Stat("AGENTS.md"); err != nil {
		t.Errorf("jules still gets AGENTS.md until the target is removed: %v", err)
	}
}

func TestSync_RemovingAClosingTargetKeepsAGENTSWhileAnotherToolUsesIt(t *testing.T) {
	for name, c := range map[string]struct {
		other string
		kept  bool
	}{
		"codex reads it":              {other: "codex", kept: true},
		"claude's CLAUDE.md links it": {other: "claude", kept: true},
		"gemini does not use it":      {other: "gemini"},
	} {
		t.Run(name, func(t *testing.T) {
			seedClosingTargetProject(t, c.other+", jules")
			if err := runSyncOnce(".", nil, false, false, "off", 1); err != nil {
				t.Fatal(err)
			}
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: ["+c.other+"]\ngitignore:\n  enabled: false\n")

			if err := runSyncOnce(".", nil, false, false, "off", 1); err != nil {
				t.Fatal(err)
			}

			if _, err := os.Stat("AGENTS.md"); (err == nil) != c.kept {
				t.Errorf("AGENTS.md kept = %t, want %t", err == nil, c.kept)
			}
		})
	}
}

func TestTargetsMatchDefault_WithAndWithoutClosingTargets(t *testing.T) {
	for name, targets := range map[string][]string{"all": allTargetNames(), "open": openTargetNames()} {
		if !targetsMatchDefault(targets) {
			t.Errorf("%s targets should count as every target", name)
		}
	}
	if targetsMatchDefault(openTargetNames()[1:]) {
		t.Error("a list without one open target is a selection")
	}
}
