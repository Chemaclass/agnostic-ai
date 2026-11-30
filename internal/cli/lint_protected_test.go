package cli

import (
	"bytes"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
)

func TestLint_WarnsWhenAProtectedPathCoversAFileSyncWrites(t *testing.T) {
	dir := budgetProject(t, "targets: [claude, codex]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/settings/protected.yaml"),
		"protected:\n  paths: [.claude/**, composer.lock]\n  reason: Hands off.\n")
	out, err := runCLI(t, "lint")
	if err != nil {
		t.Fatalf("the finding is a warning: %v\n%s", err, out)
	}
	lines := strings.Join(findingLines(out, "LINT022"), "\n")
	for _, want := range []string{"protected.yaml", ".claude/**", ".claude/settings.json"} {
		if !strings.Contains(lines, want) {
			t.Errorf("LINT022 lacks %s:\n%s", want, out)
		}
	}
	if strings.Contains(lines, "composer.lock") {
		t.Errorf("a path sync does not write was flagged:\n%s", out)
	}
	if _, err := runCLI(t, "lint", "--strict"); err == nil {
		t.Error("lint --strict should fail on LINT022")
	}
}

func TestLint_ProtectedPathsSyncDoesNotWriteAreClean(t *testing.T) {
	dir := budgetProject(t, "targets: [claude, codex]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/settings/protected.yaml"),
		"protected:\n  paths: [.github/**, composer.lock]\n")
	out, err := runCLI(t, "lint", "--strict")
	if err != nil || len(findingLines(out, "LINT022")) != 0 {
		t.Errorf("unexpected findings: %v\n%s", err, out)
	}
}

// A path that also covers the settings spec protects the source, so the
// advice to protect the source instead does not apply.
func TestLint_SkipsAProtectedPathThatCoversItsOwnSpec(t *testing.T) {
	dir := budgetProject(t, "targets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/settings/protected.yaml"),
		"protected:\n  paths: [\"**\", .claude/**]\n")
	out, err := runCLI(t, "lint")
	if err != nil {
		t.Fatalf("lint: %v\n%s", err, out)
	}
	lines := findingLines(out, "LINT022")
	if len(lines) != 1 || !strings.Contains(lines[0], "protected path .claude/**") {
		t.Errorf("want one LINT022 for .claude/** only:\n%s", out)
	}
}

func TestLint_ReportsATargetItCannotRenderAndChecksTheRest(t *testing.T) {
	dir := budgetProject(t, "targets: [claude, codex]\noutputs:\n  claude:\n    mcp-file: other.json\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/mcps/off.yaml"), "command: srv\ndisabled: true\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/settings/protected.yaml"),
		"protected:\n  paths: [.codex/**]\n")
	out, err := runCLI(t, "lint")
	if err != nil {
		t.Fatalf("a target that fails to render must not abort lint: %v\n%s", err, out)
	}
	lines := strings.Join(findingLines(out, "LINT022"), "\n")
	if !strings.Contains(lines, "claude") || !strings.Contains(lines, "could not render") {
		t.Errorf("no finding for the claude render failure:\n%s", out)
	}
	if !strings.Contains(lines, ".codex/hooks.json") {
		t.Errorf("codex output was not checked:\n%s", out)
	}
}

func TestLint_ReportsAnInvalidProtectedBlock(t *testing.T) {
	dir := budgetProject(t, "targets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/settings/protected.yaml"),
		"protected:\n  paths: [\"../outside\"]\n")
	out, err := runCLI(t, "lint")
	if err == nil || len(findingLines(out, "LINT023")) != 1 {
		t.Errorf("want one LINT023 error: %v\n%s", err, out)
	}
}

func TestLint_QuietProtectedPathPreviewKeepsAdapterWarningLocal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture requires a POSIX shell")
	}
	dir := budgetProject(t, "targets: [acme]\n")
	warningAdapterOnPath(t, "acme")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/settings/protected.yaml"), "protected:\n  paths: [acme.md]\n")
	var legacy bytes.Buffer
	previous := adapters.Warner()
	adapters.SetWarner(&legacy)
	t.Cleanup(func() { adapters.SetWarner(previous) })

	_, stderr, err := runSplit(t, "lint", "-q")
	if err != nil {
		t.Fatal(err)
	}
	if all := stderr + legacy.String(); strings.Contains(all, "! acme: heads up") {
		t.Errorf("quiet lint reported an adapter preview warning: %q", all)
	}
}

func TestLint_ProtectedPathPreviewKeepsReviewNotesLocal(t *testing.T) {
	dir := budgetProject(t, "targets: [codex, opencode]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/settings/protected.yaml"), "protected:\n  paths: [AGENTS.md]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/reviews/paths.md"), "---\ndescription: Paths\n---\nCheck {{$AGENTS_DIR}} stays tidy.\n")
	legacy := adapters.DefaultNotes()
	legacy.ResetCoverageNotes()
	t.Cleanup(legacy.ResetCoverageNotes)

	out, err := runCLI(t, "lint")
	if err != nil || len(findingLines(out, "LINT022")) == 0 {
		t.Fatalf("lint did not check the protected entry point: %v\n%s", err, out)
	}
	if count := legacy.PendingCoverageNotesCount(); count != 0 {
		t.Errorf("entry-point preview recorded %d notes in the shared collector", count)
	}
}
