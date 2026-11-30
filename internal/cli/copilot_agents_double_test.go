package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	vscodeSettings  = ".vscode/settings.json"
	agentsMdOff     = `"chat.useAgentsMdFile": false`
	copilotBothNote = "note: copilot: .vscode/settings.json keeps chat.useAgentsMdFile on"
)

func hasNote(notes []string, want string) bool {
	return slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, want) })
}

func copilotBudgetLine(t *testing.T) string {
	t.Helper()
	out, _ := runCLI(t, "lint")
	for _, line := range findingLines(out, "LINT011") {
		_, message, _ := strings.Cut(line, ": ")
		targets, _, _ := strings.Cut(message, " load")
		if slices.Contains(strings.Split(targets, ", "), "copilot") {
			return line
		}
	}
	return ""
}

// VS Code reads both .github/copilot-instructions.md and the root
// AGENTS.md, which carry the same body, so sync turns AGENTS.md off in
// the workspace settings and VS Code loads the text once (#2247).
func TestSync_TurnsOffVSCodeAGENTSMdWhenCopilotSharesTheRootFile(t *testing.T) {
	budgetProject(t, "targets: [copilot, codex]\nlint:\n  instructions-words: 100\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(80)+"\n")

	notes := syncNotes(t)
	if got := readFile(t, vscodeSettings); !strings.Contains(got, agentsMdOff) {
		t.Errorf("%s lacks %s:\n%s", vscodeSettings, agentsMdOff, got)
	}
	if hasNote(notes, "note: copilot:") {
		t.Errorf("VS Code loads the text once, so no note:\n%s", strings.Join(notes, "\n"))
	}
	if line := copilotBudgetLine(t); line != "" {
		t.Errorf("VS Code no longer reads AGENTS.md, so copilot stays under budget:\n%s", line)
	}
	runSyncOK(t, "--check")
}

// The user's own value wins: sync leaves it, notes the double load, and
// lint counts both files.
func TestSync_KeepsTheUsersVSCodeAGENTSMdSetting(t *testing.T) {
	budgetProject(t, "targets: [copilot, codex]\nlint:\n  instructions-words: 100\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(80)+"\n")
	writeFile(t, vscodeSettings, "{\n  \"chat.useAgentsMdFile\": true\n}\n")

	notes := syncNotes(t)
	if got := readFile(t, vscodeSettings); !strings.Contains(got, `"chat.useAgentsMdFile": true`) {
		t.Errorf("sync replaced the user's value:\n%s", got)
	}
	if !hasNote(notes, copilotBothNote) {
		t.Errorf("no note %q in:\n%s", copilotBothNote, strings.Join(notes, "\n"))
	}
	if line := copilotBudgetLine(t); !strings.Contains(line, "AGENTS.md ") {
		t.Errorf("copilot's line lacks the AGENTS.md VS Code loads:\n%s", line)
	}
}

// Without another target writing AGENTS.md, nothing is turned off.
func TestSync_LeavesVSCodeSettingsAloneWithoutARootAGENTSMd(t *testing.T) {
	for name, config := range map[string]string{
		"copilot alone":       "targets: [copilot]\n",
		"unmanaged AGENTS.md": "targets: [copilot, codex]\nsync:\n  unmanaged: [AGENTS.md]\n",
	} {
		t.Run(name, func(t *testing.T) {
			budgetProject(t, config)
			writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(20)+"\n")

			notes := syncNotes(t)
			if _, err := os.Stat(vscodeSettings); err == nil {
				t.Errorf("%s written:\n%s", vscodeSettings, readFile(t, vscodeSettings))
			}
			if hasNote(notes, "note: copilot:") {
				t.Errorf("unexpected note:\n%s", strings.Join(notes, "\n"))
			}
		})
	}
}

// Dropping the AGENTS.md target releases the key sync set.
func TestSync_RemovingTheAGENTSMdTargetReleasesTheVSCodeSetting(t *testing.T) {
	budgetProject(t, "targets: [copilot, codex]\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(20)+"\n")
	writeFile(t, vscodeSettings, "{\n  \"editor.tabSize\": 2\n}\n")
	runSyncOK(t)

	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot]\n")
	runSyncOK(t)
	got := readFile(t, vscodeSettings)
	if strings.Contains(got, "chat.useAgentsMdFile") || !strings.Contains(got, "editor.tabSize") {
		t.Errorf("want only the user's key left:\n%s", got)
	}
}

func TestSync_LeavesVSCodeSettingUnsetWithCopilotInstructionsOverride(t *testing.T) {
	budgetProject(t, "targets: [copilot, codex]\noutputs:\n  copilot:\n    file: COPILOT.md\n")
	const instructions = "Keep project context."
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", instructions+"\n")

	runSyncOK(t)
	for _, path := range []string{"AGENTS.md", "COPILOT.md"} {
		if got := readFile(t, path); !strings.Contains(got, instructions) {
			t.Errorf("%s lacks the project instructions:\n%s", path, got)
		}
	}
	if raw, err := os.ReadFile(vscodeSettings); !os.IsNotExist(err) {
		t.Errorf("expected %s to remain absent, got %s and %v", vscodeSettings, raw, err)
	}
}

func TestLintBudget_CountsOnlyRootAGENTSMdWithCopilotInstructionsOverride(t *testing.T) {
	budgetProject(t, "targets: [copilot, codex]\noutputs:\n  copilot:\n    file: COPILOT.md\nlint:\n  instructions-words: 100\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(80)+"\n")
	if line := copilotBudgetLine(t); line != "" {
		t.Errorf("80 words in AGENTS.md should fit the budget:\n%s", line)
	}

	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(120)+"\n")
	if line := copilotBudgetLine(t); !strings.Contains(line, "AGENTS.md") || strings.Contains(line, "COPILOT.md") {
		t.Errorf("copilot's budget should name only AGENTS.md:\n%s", line)
	}
}

func TestSync_KeepsVSCodeProtectionForAbsoluteNativeCopilotPath(t *testing.T) {
	base := "targets: [copilot, codex]\nlint:\n  instructions-words: 100\n"
	dir := budgetProject(t, base)
	native := filepath.Join(dir, filepath.FromSlash(vscodeCopilotInstructions))
	writeFile(t, "agnostic-ai.yaml", "version: 1\n"+base+"outputs:\n  copilot:\n    file: "+strconv.Quote(filepath.ToSlash(native))+"\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(80)+"\n")

	runSyncOK(t)
	if got, err := os.ReadFile(vscodeSettings); err != nil || !strings.Contains(string(got), agentsMdOff) {
		t.Errorf("absolute native path should still set %s, got %q and %v", agentsMdOff, got, err)
	}
	writeFile(t, vscodeSettings, `{"chat.useAgentsMdFile": true}`+"\n")
	if line := copilotBudgetLine(t); !strings.Contains(line, "AGENTS.md ") || !strings.Contains(line, "copilot-instructions.md ") {
		t.Errorf("the budget should include both native files with the user's setting:\n%s", line)
	}
}

func TestSync_KeepsVSCodeProtectionForNativeCopilotCaseAlias(t *testing.T) {
	base := "targets: [copilot, codex]\n"
	budgetProject(t, base)
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(20)+"\n")
	runSyncOK(t)
	const alternate = ".github/COPILOT-INSTRUCTIONS.md"
	if _, err := os.Stat(alternate); os.IsNotExist(err) {
		t.Skip("the temp filesystem distinguishes these paths")
	}
	writeFile(t, "agnostic-ai.yaml", "version: 1\n"+base+"outputs:\n  copilot:\n    file: "+alternate+"\n")

	runSyncOK(t)
	if got, err := os.ReadFile(vscodeSettings); err != nil || !strings.Contains(string(got), agentsMdOff) {
		t.Errorf("the existing native file's case alias should still set %s, got %q and %v", agentsMdOff, got, err)
	}
}

func TestSync_KeepsVSCodeProtectionForFreshNativeCopilotCaseAlias(t *testing.T) {
	budgetProject(t, "targets: [copilot, codex]\noutputs:\n  copilot:\n    file: .github/COPILOT-INSTRUCTIONS.md\n")
	if !caseInsensitiveFS(".") {
		t.Skip("the temp filesystem distinguishes the native path from the case alias")
	}
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(20)+"\n")

	runSyncOK(t)
	if got, err := os.ReadFile(vscodeSettings); err != nil || !strings.Contains(string(got), agentsMdOff) {
		t.Errorf("a fresh native file's case alias should still set %s, got %q and %v", agentsMdOff, got, err)
	}
	runSyncOK(t, "--check")
}

func TestSync_ReleasesVSCodeSettingAfterCopilotInstructionsOverride(t *testing.T) {
	budgetProject(t, "targets: [copilot, codex]\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "Keep project context.\n")
	writeFile(t, vscodeSettings, userSettings)
	runSyncOK(t)
	if got := readFile(t, vscodeSettings); !strings.Contains(got, agentsMdOff) {
		t.Fatalf("%s lacks the sync-owned %s:\n%s", vscodeSettings, agentsMdOff, got)
	}

	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot, codex]\noutputs:\n  copilot:\n    file: COPILOT.md\n")
	runSyncOK(t)
	assertOnlyUserSettings(t, vscodeSettings)
}

// A legacy rules file at Copilot's entry point is still read next to
// AGENTS.md, so the setting goes in too.
func TestSync_TurnsOffVSCodeAGENTSMdWithALegacyRulesFile(t *testing.T) {
	budgetProject(t, "targets: [copilot, codex]\noutputs:\n  copilot:\n    rules-file: .github/copilot-instructions.md\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(20)+"\n")

	runSyncOK(t)
	if got := readFile(t, vscodeSettings); !strings.Contains(got, agentsMdOff) {
		t.Errorf("%s lacks %s:\n%s", vscodeSettings, agentsMdOff, got)
	}
}
