package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const codexToolsNote = "`tools` on 1 agent has no effect on codex"

const acceptCodexTools = `coverage:
  accept:
    - target: codex
      kind: agents
      field: tools
      reason: Codex limits come from sandbox_mode.
`

const failOnNotes = `coverage:
  fail-on-notes: true
`

const failOnNotesAcceptingTools = `coverage:
  fail-on-notes: true
  accept:
    - target: [codex]
      kind: agents
      field: tools
      reason: Codex limits come from sandbox_mode.
`

var codexAgentFile = filepath.Join(".codex", "agents", "rev.toml")

// setupCoverageAcceptProject writes one agent whose portable `tools` list
// raises a field note on codex, with config appended to the base config.
func setupCoverageAcceptProject(t *testing.T, config string) {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n"+config)
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "rev.md"), "---\nname: rev\ndescription: Reviews code.\ntools: [Read, Grep]\n---\nReview.\n")
	testutil.Chdir(t, dir)
	silence(t)
	captureLogOut(t)
}

func withVerbosity(t *testing.T, level int) {
	t.Helper()
	prev := verbosity
	verbosity = level
	t.Cleanup(func() { verbosity = prev })
}

func TestSync_AcceptedCoverageNoteStopsPrinting(t *testing.T) {
	setupCoverageAcceptProject(t, acceptCodexTools)
	notes := new(bytes.Buffer)

	if err := runSyncOnce(".", nil, false, false, "off", 1, runOutputWithNotes(notes)); err != nil {
		t.Fatal(err)
	}

	if strings.Contains(notes.String(), codexToolsNote) {
		t.Errorf("an accepted note still printed:\n%s", notes)
	}
	if strings.Contains(notes.String(), "accepted") {
		t.Errorf("a plain sync should not list accepted notes:\n%s", notes)
	}
}

func TestSync_VerboseListsAcceptedCoverageNoteWithReason(t *testing.T) {
	setupCoverageAcceptProject(t, acceptCodexTools)
	notes := new(bytes.Buffer)
	withVerbosity(t, levelVerbose+1)

	if err := runSyncOnce(".", nil, false, false, "off", 1, runOutputWithNotes(notes)); err != nil {
		t.Fatal(err)
	}

	want := "  accepted: " + codexToolsNote + " (Codex uses tools as a configuration table, not a Claude-style allowlist; set x-codex.tools for Codex-native tool settings)\n    reason: Codex limits come from sandbox_mode.\n"
	if !strings.Contains(notes.String(), want) {
		t.Errorf("sync -vv should list the accepted note with its reason, want %q in:\n%s", want, notes)
	}
}

func TestSync_OnUnsupportedErrorStillIgnoresCoverageNotes(t *testing.T) {
	setupCoverageAcceptProject(t, "on-unsupported: error\n")

	if err := runSyncOnce(".", nil, false, false, "off", 1, runOutputWithNotes(io.Discard)); err != nil {
		t.Fatalf("on-unsupported: error never failed on a coverage note: %v", err)
	}
}

func TestSync_FailOnNotesIgnoresAcceptedNote(t *testing.T) {
	setupCoverageAcceptProject(t, failOnNotesAcceptingTools)

	if err := runSyncOnce(".", nil, false, false, "off", 1, runOutputWithNotes(io.Discard)); err != nil {
		t.Fatalf("an accepted note must not fail coverage.fail-on-notes: %v", err)
	}
	if _, err := os.Stat(codexAgentFile); err != nil {
		t.Errorf("sync should have written the agent: %v", err)
	}
}

func TestSync_FailOnNotesIgnoresUserOwnedDestinations(t *testing.T) {
	for _, tc := range []struct {
		name, targets, source, body, unmanaged, extraMeta string
	}{
		{"scoped Codex rule", "codex", "rules/svc/place.md", "Use {{$RULES_DIR}}.", "svc/AGENTS.md", ""},
		{"scoped OpenCode rule", "opencode", "rules/svc/place.md", "Use {{$RULES_DIR}}.", "svc/AGENTS.md", ""},
		{"root rule", "codex", "rules/place.md", "Use {{$RULES_DIR}}.", "AGENTS.md", ""},
		{"root review", "codex, opencode", "reviews/place.md", "Use {{$AGENTS_DIR}}.", "AGENTS.md", ""},
		{"scoped review", "codex, opencode", "reviews/svc/place.md", "Use {{$AGENTS_DIR}}.", "svc/AGENTS.md", ""},
		{"native Qwen path rule", "qwen", "rules/place.md", "Ask {{$AGENT:reviewer}}.", ".qwen/rules/place.md", "paths: ['svc/**']\n"},
		{"native Antigravity rule trigger", "antigravity", "rules/place.md", "Keep it here.", ".agents/rules/place.md", "x-antigravity: {trigger: unknown}\n"},
		{"native Cline rule fallback", "cline", "rules/place.md", "Keep it here.", ".clinerules/place.md", "alwaysApply: false\n"},
		{"native skill", "codex", "skills/place/SKILL.md", "Use {{$RULES_DIR}}.", ".agents/skills/place/", ""},
		{"native skill arguments", "codex", "skills/place/SKILL.md", "Use $ARGUMENTS.", ".agents/skills/place/", ""},
		{"native agent", "codex", "agents/place.md", "Use {{$RULES_DIR}}.", ".codex/agents/", ""},
		{"native agent field", "codex", "agents/place.md", "Read the change.", ".codex/agents/", "tools: [Read, Grep]\n"},
		{"native agent model", "codex", "agents/place.md", "Read the change.", ".codex/agents/", "model: sonnet\n"},
		{"native Junie limit fallback", "junie", "agents/place.md", "Read the change.", ".junie/agents/", "x-junie: {maxTurns: invalid}\n"},
		{"native command field", "cursor", "commands/place.md", "Read the change.", ".cursor/commands/", "allowed-tools: [Read]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+tc.targets+"]\nsync:\n  unmanaged: ["+tc.unmanaged+"]\n"+failOnNotes)
			if strings.HasPrefix(tc.unmanaged, "svc/") {
				writeFile(t, filepath.Join(dir, "svc", "AGENTS.md"), "Local instructions.\n")
			}
			meta := "name: place\ndescription: Shows where to put a change.\n" + tc.extraMeta
			writeFile(t, filepath.Join(dir, ".agnostic-ai", filepath.FromSlash(tc.source)), "---\n"+meta+"---\n"+tc.body+"\n")
			testutil.Chdir(t, dir)
			silence(t)
			captureLogOut(t)
			notes := new(bytes.Buffer)

			if err := runSyncOnce(".", nil, false, false, "off", 1, runOutputWithNotes(notes)); err != nil {
				t.Errorf("strict sync rejected a user-owned destination: %v\n%s", err, notes)
			}
			for _, message := range []string{"has no effect", "verbatim", "so sync wrote"} {
				if strings.Contains(notes.String(), message) {
					t.Errorf("a note describes a user-owned destination:\n%s", notes)
				}
			}
		})
	}
}

func TestSync_FailOnNotesCountsARuleWithAManagedDestinationOnce(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\nsync:\n  unmanaged: [svc/AGENTS.md]\n"+failOnNotes)
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "place.md"), "---\nname: place\nscope: svc\npaths: [other/**]\n---\nUse {{$RULES_DIR}}.\n")
	testutil.Chdir(t, dir)
	silence(t)
	captureLogOut(t)
	notes := new(bytes.Buffer)

	err := runSyncOnce(".", nil, false, false, "off", 1, runOutputWithNotes(notes))
	if err == nil || !strings.Contains(err.Error(), "1 coverage note not accepted") {
		t.Errorf("strict sync should reject the rule with a managed destination: %v", err)
	}
	const want = "`{{$RULES_DIR}}` on 1 rule has no effect on codex"
	if strings.Count(notes.String(), want) != 1 {
		t.Errorf("want one note for the rule, got:\n%s", notes)
	}
}

func TestSync_FailOnNotesIgnoresUserOwnedEllipsisReview(t *testing.T) {
	testutil.TempCwd(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [ellipsis]\nsync:\n  unmanaged: [.ellipsis/code-review.yaml]\n"+failOnNotes)
	writeFile(t, filepath.Join(".agnostic-ai", "reviews", "place.md"), "---\nname: place\n---\nUse {{$RULES_DIR}}.\n")
	writeFile(t, filepath.Join(".agnostic-ai", "settings", "ellipsis.yaml"), "x-ellipsis:\n  reviewer:\n    name: project-review\n    harness:\n      type: claude_code\n      model: claude-opus-5-5\n")

	if out, err := runCLI(t, "sync"); err != nil || strings.Contains(out, "{{$RULES_DIR}}") {
		t.Errorf("strict sync reported a note about the user-owned review: %v\n%s", err, out)
	}
}

func TestSync_FailOnNotesFailsOnUnacceptedNote(t *testing.T) {
	setupCoverageAcceptProject(t, failOnNotes)
	notes := new(bytes.Buffer)

	err := runSyncOnce(".", nil, false, false, "off", 1, runOutputWithNotes(notes))

	if err == nil || !strings.Contains(err.Error(), "coverage.fail-on-notes") || !strings.Contains(err.Error(), "coverage.accept") {
		t.Fatalf("an unaccepted note must fail coverage.fail-on-notes and point at coverage.accept, got %v", err)
	}
	if !strings.Contains(notes.String(), codexToolsNote) {
		t.Errorf("the failing note should print:\n%s", notes)
	}
	if _, statErr := os.Stat(codexAgentFile); !os.IsNotExist(statErr) {
		t.Errorf("a failed sync should roll back its writes: %v", statErr)
	}
}

func TestSyncJSON_FailOnNotesFailsAndRollsBack(t *testing.T) {
	setupCoverageAcceptProject(t, failOnNotes)

	out, err := runCLI(t, "sync", "--json")

	if err == nil || !strings.Contains(err.Error(), "coverage.fail-on-notes") {
		t.Fatalf("sync --json must fail on an unaccepted note, got %v\n%s", err, out)
	}
	if !strings.Contains(out, "coverage.fail-on-notes") {
		t.Errorf("the JSON errors should name the failure:\n%s", out)
	}
	if !strings.Contains(out, `"message": "`+codexToolsNote) {
		t.Errorf("the JSON notes should list the note that failed the run:\n%s", out)
	}
	if _, statErr := os.Stat(codexAgentFile); !os.IsNotExist(statErr) {
		t.Errorf("a failed sync --json should roll back its writes: %v", statErr)
	}
}

func TestSyncJSON_FailOnNotesPassesWhenAccepted(t *testing.T) {
	setupCoverageAcceptProject(t, failOnNotesAcceptingTools)

	if out, err := runCLI(t, "sync", "--json"); err != nil {
		t.Fatalf("an accepted note must not fail sync --json: %v\n%s", err, out)
	}
	if _, err := os.Stat(codexAgentFile); err != nil {
		t.Errorf("sync --json should have written the agent: %v", err)
	}
}

func TestSyncCheck_FailOnNotesFailsOnUnacceptedNote(t *testing.T) {
	setupCoverageAcceptProject(t, failOnNotesAcceptingTools)
	syncProject(t)
	if out, err := runCLI(t, "sync", "--check"); err != nil {
		t.Fatalf("an in-sync project with every note accepted should pass --check: %v\n%s", err, out)
	}
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n"+failOnNotes)

	for _, args := range [][]string{{"sync", "--check"}, {"sync", "--check", "--json"}} {
		out, stderr, err := runSplit(t, args...)
		if err == nil || !strings.Contains(err.Error(), "coverage.fail-on-notes") {
			t.Errorf("%v must fail on an unaccepted note, got %v\n%s", args, err, out)
		}
		if !strings.Contains(stderr, codexToolsNote) {
			t.Errorf("%v should print the failing note:\n%s", args, stderr)
		}
	}
	for _, args := range [][]string{{"sync", "--check", "--json"}, {"sync", "--plan", "--json"}, {"sync", "--dry-run", "--json"}} {
		out, _, _ := runSplit(t, args...)
		var report struct {
			Errors []errorRecord `json:"errors"`
		}
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Errorf("%v should still print its report: %v\n%s", args, err, out)
			continue
		}
		if len(report.Errors) != 1 || report.Errors[0].Target != "agnostic-ai" || !strings.Contains(report.Errors[0].Message, "coverage.fail-on-notes") {
			t.Errorf("%v should report the failure in errors, got %+v", args, report.Errors)
		}
	}
}

func TestSync_QuietGateFailureStillNamesTheNotes(t *testing.T) {
	setupCoverageAcceptProject(t, failOnNotes)
	root := NewRootCmd("test")
	root.SetOut(io.Discard)
	var stderr bytes.Buffer
	root.SetErr(&stderr)
	_, runErr := Execute(t.Context(), root, []string{"-q", "sync"})
	if runErr == nil {
		t.Fatal("an unaccepted note must fail coverage.fail-on-notes under -q")
	}
	if !strings.Contains(stderr.String(), codexToolsNote) {
		t.Errorf("sync -q should still print the failing note on stderr:\n%s", &stderr)
	}
}

func TestSync_FailOnNotesRespectsConfiguredWriter(t *testing.T) {
	setupCoverageAcceptProject(t, failOnNotes)

	stderr := captureStderr(t, func() {
		root := NewRootCmd("test")
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		if _, err := Execute(t.Context(), root, []string{"sync"}); err == nil || !strings.Contains(err.Error(), "coverage.fail-on-notes") {
			t.Errorf("expected a coverage failure, got %v", err)
		}
	})
	if strings.Contains(stderr, codexToolsNote) {
		t.Errorf("sync printed a note despite the configured discard writer: %q", stderr)
	}
}

func TestSync_RejectsUnknownAcceptTarget(t *testing.T) {
	setupCoverageAcceptProject(t, `coverage:
  accept:
    - target: [codex, codx]
      kind: agents
      field: tools
      reason: Typo.
`)

	_, err := runCLI(t, "sync")

	if err == nil || !strings.Contains(err.Error(), `coverage.accept[0]: unknown target "codx" (did you mean codex?)`) {
		t.Errorf("an unknown accept target should fail config loading, got %v", err)
	}
}

func TestLint_WarnsOnAcceptEntryThatMatchesNoNote(t *testing.T) {
	setupCoverageAcceptProject(t, acceptCodexTools+`    - target: codex
      kind: agents
      field: model
      reason: Stale entry.
`)

	out, err := runCLI(t, "lint")

	if err != nil {
		t.Fatalf("a stale accept entry is a warning, not an error: %v\n%s", err, out)
	}
	if !strings.Contains(out, "LINT024 [warn] agnostic-ai.yaml: coverage.accept entry codex agents `model` matches no coverage note") {
		t.Errorf("lint should warn on the stale entry:\n%s", out)
	}
	if strings.Contains(out, "`tools` matches no") {
		t.Errorf("lint flagged an entry that matches a note:\n%s", out)
	}
}

func TestLint_TargetThatFailsToEmitIsAFindingNotAFailure(t *testing.T) {
	setupCoverageAcceptProject(t, "")
	failingAdapterOnPath(t, "flaky")
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex, flaky]\n"+acceptCodexTools+`    - target: flaky
      kind: agents
      field: tools
      reason: Unchecked.
`)

	out, err := runCLI(t, "lint")

	if err != nil {
		t.Fatalf("an emit error must not abort lint: %v\n%s", err, out)
	}
	if !strings.Contains(out, "LINT024 [warn] agnostic-ai.yaml: coverage.accept entries for flaky were not checked") {
		t.Errorf("lint should report the target it could not check:\n%s", out)
	}
	if strings.Contains(out, "matches no coverage note") {
		t.Errorf("an entry on a target that failed to emit is not stale:\n%s", out)
	}
}

func TestLint_SkipsAcceptTargetsThatAreNotEnabled(t *testing.T) {
	setupCoverageAcceptProject(t, `coverage:
  accept:
    - target: [codex, gemini, cursor]
      kind: agents
      field: tools
      reason: Only some targets are enabled.
`)

	out, err := runCLI(t, "lint", "--strict")

	if err != nil {
		t.Fatalf("an entry for a target not in targets should not fail lint --strict: %v\n%s", err, out)
	}
	if strings.Contains(out, "LINT024") {
		t.Errorf("unexpected LINT024 for targets that are not enabled:\n%s", out)
	}
}

func TestLint_AcceptEntryThatMatchesPassesClean(t *testing.T) {
	setupCoverageAcceptProject(t, acceptCodexTools)

	out, err := runCLI(t, "lint", "--strict")

	if err != nil {
		t.Fatalf("a matching accept entry should lint clean: %v\n%s", err, out)
	}
	if strings.Contains(out, "LINT024") {
		t.Errorf("unexpected LINT024:\n%s", out)
	}
}

func TestDoctor_ShowsAcceptedCoverageNoteCount(t *testing.T) {
	setupCoverageAcceptProject(t, acceptCodexTools)
	syncProject(t)

	out, _ := runDoctor(t)

	if !strings.Contains(out, "Coverage notes:\n  1 accepted (sync -vv lists them)\n") {
		t.Errorf("doctor should show the accepted note count:\n%s", out)
	}

	out, _ = runDoctor(t, "--json")
	var report struct {
		CoverageAccepted int `json:"coverage_accepted"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("doctor --json: %v\n%s", err, out)
	}
	if report.CoverageAccepted != 1 {
		t.Errorf("doctor --json coverage_accepted = %d, want 1", report.CoverageAccepted)
	}
}
