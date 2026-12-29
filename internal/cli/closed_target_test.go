package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func seedProjectWithTargets(t *testing.T, targets string) {
	t.Helper()
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	dir := testutil.TempCwd(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+targets+"]\ngitignore:\n  enabled: false\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "AGNOSTIC_AI.md"), "Root\n")
	silence(t)
}

func assertSaysJulesClosed(t *testing.T, err error, wants ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("want an error that says Jules closed, got none")
	}
	for _, want := range append(wants, "Google closes Jules") {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q: %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "did you mean") {
		t.Errorf("a closed target is no typo: %v", err)
	}
}

func TestClosedTarget_StopsEveryCommandThatLoadsTheConfig(t *testing.T) {
	for _, args := range [][]string{
		{"sync"}, {"sync", "--check"}, {"sync", "--dry-run"}, {"lint"}, {"validate"}, {"doctor"}, {"use", "codex"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			seedProjectWithTargets(t, "codex, jules")

			_, err := runCLI(t, args...)

			assertSaysJulesClosed(t, err, "agnostic-ai.yaml", "remove jules from targets")
			if _, statErr := os.Stat("AGENTS.md"); statErr == nil {
				t.Error("the command wrote AGENTS.md before it stopped")
			}
		})
	}
}

func TestClosedTarget_NamesTheLocalFileThatSelectsIt(t *testing.T) {
	seedProjectWithTargets(t, "codex")
	writeFile(t, "agnostic-ai.local.yaml", "targets: [jules]\n")

	_, err := runCLI(t, "lint")

	assertSaysJulesClosed(t, err, "agnostic-ai.local.yaml: targets")
}

func TestClosedTarget_NamedOnTheCommandLine(t *testing.T) {
	for _, args := range [][]string{
		{"use", "jules"}, {"sync", "-t", "jules"}, {"import", "jules"}, {"compare", "claude", "jules"}, {"sync", "--scope", "user", "-t", "jules"},
		{"sync", "--only", "jules"}, {"sync", "--except", "jules"}, {"revert", "--only", "jules"}, {"graph", "--target", "jules"},
		{"doctor", "environment", "-t", "jules"}, {"init", "--from", "jules"},
		{"packs", "apply", "./pack", "--targets", "jules"}, {"packs", "check", "./pack", "--targets", "jules"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			seedProjectWithTargets(t, "codex")

			_, err := runCLI(t, args...)

			assertSaysJulesClosed(t, err)
		})
	}
}

func TestClosedTarget_PipedToInit(t *testing.T) {
	_, err := parsePipedSelection("codex,jules")

	assertSaysJulesClosed(t, err)
}

func TestClosedTarget_LeftInCoverageAccept(t *testing.T) {
	seedProjectWithTargets(t, "codex")
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\ncoverage:\n  accept:\n    - target: jules\n      kind: skills\n      field: model\n      reason: no skills\n")

	_, err := runCLI(t, "lint")

	assertSaysJulesClosed(t, err, "coverage.accept[0]", "remove jules from this entry")
}

func TestClosedTarget_LeftInATargetBlock(t *testing.T) {
	seedProjectWithTargets(t, "codex")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "Root\n\n::target jules\nOnly Jules.\n::end\n")

	out, err := runCLI(t, "validate")

	if err == nil || !strings.Contains(out+err.Error(), "remove the ::target jules block") {
		t.Errorf("validate does not say to remove the block: %v\n%s", err, out)
	}
}

func TestClosedTarget_IsNotOffered(t *testing.T) {
	if slices.Contains(allTargetNames(), "jules") {
		t.Error("jules is still a target")
	}
	seedProjectWithTargets(t, "codex")
	_, err := runCLI(t, "use", "nosuchtool")
	if err == nil || strings.Contains(err.Error(), "jules") {
		t.Errorf("use offers jules: %v", err)
	}
}

func TestClosedTarget_RemovingItKeepsAGENTSWhileAnotherToolUsesIt(t *testing.T) {
	for name, c := range map[string]struct {
		other string
		kept  bool
	}{
		"codex reads it":              {other: "codex", kept: true},
		"claude's CLAUDE.md links it": {other: "claude", kept: true},
		"gemini does not use it":      {other: "gemini"},
	} {
		t.Run(name, func(t *testing.T) {
			// amp stands in for jules: an earlier version wrote the same shared file for it.
			seedProjectWithTargets(t, c.other+", amp")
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

func TestClosedTarget_ErrorCarriesTheUnknownTargetCode(t *testing.T) {
	seedProjectWithTargets(t, "jules")

	_, err := runCLI(t, "sync")

	if got := errs.CodeOf(err); got != errs.CodeSyncTargetUnknown {
		t.Errorf("code = %q, want %q", got, errs.CodeSyncTargetUnknown)
	}
}
