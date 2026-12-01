package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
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

func TestLint_CountsANativeCopilotFileAnotherTargetsRulesFileWrites(t *testing.T) {
	budgetProject(t, "targets: [copilot, claude, codex]\noutputs:\n  copilot:\n    file: COPILOT.md\n  claude:\n    rules-file: .github/copilot-instructions.md\nlint:\n  instructions-words: 100\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(40)+"\n")
	writeFile(t, ".agnostic-ai/rules/style.md", "---\ndescription: Style\ntarget: claude\n---\n"+words(60)+"\n")
	runSyncOK(t)

	line := copilotBudgetLine(t)
	if !strings.Contains(line, filepath.Join(".github", "copilot-instructions.md")) || !strings.Contains(line, "AGENTS.md ") || strings.Contains(line, "COPILOT.md") {
		t.Errorf("copilot's line should count the native rules-file and AGENTS.md:\n%s", line)
	}
	out, err := runCLI(t, "explain", "--context", "--target", "copilot", "--json")
	if err != nil {
		t.Fatalf("explain --context: %v\n%s", err, out)
	}
	if !strings.Contains(out, `"source": ".github/copilot-instructions.md"`) || strings.Contains(out, "COPILOT.md") {
		t.Errorf("explain --context should attribute the native rules-file:\n%s", out)
	}
}

func TestLint_CountsRulesInlinedInTheCopilotRulesFileOnce(t *testing.T) {
	budgetProject(t, "targets: [copilot]\noutputs:\n  copilot:\n    rules-file: .github/copilot-instructions.md\nlint:\n  instructions-words: 100\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(10)+"\n")
	writeFile(t, ".agnostic-ai/rules/style.md", "---\ndescription: Style\n---\n"+words(60)+"\n")
	runSyncOK(t)

	if line := copilotBudgetLine(t); line != "" {
		t.Errorf("the rule counted twice:\n%s", line)
	}
	out, err := runCLI(t, "explain", "--context", "--target", "copilot", "--json")
	if err != nil {
		t.Fatalf("explain --context: %v\n%s", err, out)
	}
	var report explainContextOutput
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("explain --context --json: %v\n%s", err, out)
	}
	if strings.Contains(out, `"category": "always-on rule"`) || report.OnDemand.Words != 0 {
		t.Errorf("explain --context counts the inlined rule again, on demand %d words:\n%s", report.OnDemand.Words, out)
	}
}

func TestExplainContext_DoesNotRunAnExternalAdapterForCopilot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture requires a POSIX shell")
	}
	budgetProject(t, "targets: [copilot, claude, codex, fakex]\noutputs:\n  copilot:\n    file: COPILOT.md\n  claude:\n    rules-file: .github/copilot-instructions.md\nlint:\n  instructions-words: 10\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(20)+"\n")
	bin := t.TempDir()
	marker := filepath.Join(bin, "ran")
	script := filepath.Join(bin, "agnostic-ai-adapter-fakex")
	writeFile(t, script, "#!/bin/sh\ncat >/dev/null\ntouch '"+marker+"'\nprintf '%s' '{\"protocol_version\":1,\"files\":[{\"path\":\"FAKEX.md\",\"content\":\"x\\n\"}]}'\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	runSyncOK(t)
	if err := os.Remove(marker); err != nil {
		t.Fatalf("sync did not run the fake adapter: %v", err)
	}

	if out, err := runCLI(t, "explain", "--context", "--target", "copilot"); err != nil {
		t.Fatalf("explain --context: %v\n%s", err, out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("explain --context --target copilot ran the external adapter")
	}
}

func TestSync_BackslashCopilotFileIsNotTheNativePathOffWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a backslash separates paths on Windows")
	}
	budgetProject(t, "targets: [copilot, codex]\noutputs:\n  copilot:\n    file: '.github\\copilot-instructions.md'\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(20)+"\n")

	runSyncOK(t)
	if _, err := os.Stat(`.github\copilot-instructions.md`); err != nil {
		t.Errorf("sync did not write the literal root file: %v", err)
	}
	if _, err := os.Stat(vscodeSettings); err == nil {
		t.Errorf("%s written:\n%s", vscodeSettings, readFile(t, vscodeSettings))
	}
}

func TestLintAndPlan_SeeTheReleasedVSCodeSettingBeforeTheNextSync(t *testing.T) {
	moved := "version: 1\ntargets: [copilot, claude, codex]\noutputs:\n  copilot:\n    file: COPILOT.md\n  claude:\n    file: .github/copilot-instructions.md\nlint:\n  instructions-words: 100\n"
	for name, userFalse := range map[string]bool{"sync owned": false, "user owned": true} {
		t.Run(name, func(t *testing.T) {
			budgetProject(t, "targets: [copilot, claude, codex]\nlint:\n  instructions-words: 100\n")
			writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(80)+"\n")
			if userFalse {
				writeFile(t, vscodeSettings, "{\n  "+agentsMdOff+"\n}\n")
			}
			runSyncOK(t)
			if got := readFile(t, vscodeSettings); !strings.Contains(got, agentsMdOff) {
				t.Fatalf("%s lacks %s:\n%s", vscodeSettings, agentsMdOff, got)
			}

			writeFile(t, "agnostic-ai.yaml", moved)
			line := copilotBudgetLine(t)
			countsAgents := strings.Contains(line, ".github/copilot-instructions.md") && strings.Contains(line, "AGENTS.md ")
			if countsAgents == userFalse {
				t.Errorf("lint before the second sync, AGENTS.md counted = %v, want %v:\n%s", countsAgents, !userFalse, line)
			}
			if noted := hasNote(syncNotes(t, "--dry-run"), copilotBothNote); noted == userFalse {
				t.Errorf("sync --dry-run double-load note = %v, want %v", noted, !userFalse)
			}

			runSyncOK(t)
			// Sync created the file for its key, so releasing the key removes it.
			after, _ := os.ReadFile(vscodeSettings)
			if kept := strings.Contains(string(after), agentsMdOff); kept != userFalse {
				t.Errorf("after the second sync, false kept = %v, want %v", kept, userFalse)
			}
		})
	}
}

func TestLint_CountsHandwrittenNativeCopilotFile(t *testing.T) {
	budgetProject(t, "targets: [copilot, codex]\noutputs:\n  copilot:\n    file: COPILOT.md\nlint:\n  instructions-words: 100\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(5))
	writeFile(t, vscodeCopilotInstructions, words(120))
	if line := copilotBudgetLine(t); !strings.Contains(line, vscodeCopilotInstructions) {
		t.Errorf("budget omitted native file: %q", line)
	}
}

func TestLint_OmitsNativeCopilotFileScheduledForRemoval(t *testing.T) {
	budgetProject(t, "targets: [copilot, codex]\nlint:\n  instructions-words: 100\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(120))
	runSyncOK(t)
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(5))
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot, codex]\noutputs:\n  copilot:\n    file: COPILOT.md\nlint:\n  instructions-words: 100\n")
	if line := copilotBudgetLine(t); line != "" {
		t.Errorf("budget included file that sync removes: %q", line)
	}
}

func TestLint_CountsBothNativeFilesWhenUserEnablesRootAgentsForCaseAlias(t *testing.T) {
	budgetProject(t, "targets: [copilot, codex]\noutputs:\n  copilot:\n    file: .GitHub/copilot-instructions.md\nlint:\n  instructions-words: 100\n")
	if !caseInsensitiveFS(".") {
		t.Skip("requires a case-insensitive filesystem")
	}
	writeFile(t, vscodeSettings, `{"chat.useAgentsMdFile":true}`)
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(80))
	if line := copilotBudgetLine(t); !strings.Contains(line, "AGENTS.md ") || !strings.Contains(line, "copilot-instructions.md") {
		t.Errorf("budget omitted a VS Code input: %q", line)
	}
}

func TestLint_CountsEditedNativeFileWithExistingBackup(t *testing.T) {
	budgetProject(t, "targets: [copilot,codex]\nlint: {instructions-words: 100}\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "short")
	runSyncOK(t)
	before := readFile(t, vscodeCopilotInstructions)
	writeFile(t, vscodeCopilotInstructions, before+"\n"+words(120))
	writeFile(t, vscodeCopilotInstructions+".bak", "my previous backup")
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot,codex]\noutputs: {copilot: {file: COPILOT.md}}\nlint: {instructions-words: 100}\n")
	line := copilotBudgetLine(t)
	runSyncOK(t)
	if data, err := os.ReadFile(vscodeCopilotInstructions); err != nil || !strings.Contains(string(data), words(120)) {
		t.Fatalf("expected file to survive: %v", err)
	}
	if line == "" {
		t.Error("lint underestimated retained hand edit")
	}
}

func TestExplainContext_SkipsDisabledRootAgents(t *testing.T) {
	budgetProject(t, "targets: [copilot]\nlint: {instructions-words: 100}\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(120))
	writeFile(t, vscodeSettings, `{"chat.useAgentsMdFile":false}`)
	if err := os.Symlink(t.TempDir(), "AGENTS.md"); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	out, err := runCLI(t, "explain", "--context", "--target", "copilot")
	if err != nil {
		t.Errorf("%v: %s", err, out)
	}
}

func TestLint_CountsRulesWithNestedHeadingsOnce(t *testing.T) {
	budgetProject(t, "targets: [copilot]\noutputs: {copilot: {rules-file: .github/copilot-instructions.md}}\nlint: {instructions-words: 100}\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "short")
	writeFile(t, ".agnostic-ai/rules/doc.md", "---\ndescription: Check style\n---\nRead this.\n\n## Details\n"+words(57)+"\n")
	runSyncOK(t)
	if line := copilotBudgetLine(t); line != "" {
		t.Errorf("counted nested rule twice: %s", line)
	}
}

func TestLint_CountsRootAgentsAliasBeforeFirstSync(t *testing.T) {
	budgetProject(t, "targets: [copilot,codex]\noutputs: {copilot: {file: COPILOT.md}, codex: {file: agents.md}}\nlint: {instructions-words: 100}\n")
	if !caseInsensitiveFS(".") {
		t.Skip("case sensitive volume")
	}
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(120))
	before := copilotBudgetLine(t)
	runSyncOK(t)
	after := copilotBudgetLine(t)
	if before == "" && after != "" {
		t.Errorf("lint before sync missed projected file: after %s", after)
	}
}

func TestLint_CountsNativeFileWrittenByAnotherToolsRule(t *testing.T) {
	budgetProject(t, "targets: [copilot, claude]\noutputs: {copilot: {file: COPILOT.md}, claude: {rules-dir: .github}}\nlint: {instructions-words: 100}\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "short")
	writeFile(t, ".agnostic-ai/rules/copilot-instructions.md", "---\ndescription: Check style\ntarget: claude\n---\n"+words(120)+"\n")
	before := copilotBudgetLine(t)
	runSyncOK(t)
	if data, err := os.ReadFile(vscodeCopilotInstructions); err != nil || !strings.Contains(string(data), words(120)) {
		t.Fatalf("expected file to be written: %v", err)
	}
	after := copilotBudgetLine(t)
	if before == "" || after == "" {
		t.Errorf("lint missed planned VS Code input. Before %q after %q", before, after)
	}
}

func TestLint_CountsLastNativeFileFromAnActiveExternalTarget(t *testing.T) {
	budgetProject(t, "targets: [copilot, fakex]\noutputs: {copilot: {file: COPILOT.md}}\nlint: {instructions-words: 2}\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "short")
	writingAdapterOnPath(t, "fakex", vscodeCopilotInstructions)
	runSyncOK(t)
	if content := readFile(t, vscodeCopilotInstructions); content != "from the adapter\n" {
		t.Fatalf("unexpected external output %q", content)
	}
	if line := copilotBudgetLine(t); !strings.Contains(line, vscodeCopilotInstructions) {
		t.Errorf("lint omitted the external target's last output: %q", line)
	}
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot]\noutputs: {copilot: {file: COPILOT.md}}\nlint: {instructions-words: 2}\n")
	if line := copilotBudgetLine(t); line != "" {
		t.Errorf("lint counted the removed target's stale output: %q", line)
	}
}

func TestExplainContext_SkipsLedgeredNativeSymlinkThatSyncRemoves(t *testing.T) {
	budgetProject(t, "targets: [copilot,codex]\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "short")
	runSyncOK(t)
	if err := os.Rename(".github", "github-files"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("github-files", ".github"); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := os.Remove(vscodeCopilotInstructions); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "instructions.md")
	writeFile(t, outside, words(120))
	if err := os.Symlink(outside, vscodeCopilotInstructions); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot,codex]\noutputs: {copilot: {file: COPILOT.md}}\n")
	before := contextJSON(t, "copilot")
	runSyncOK(t)
	if _, err := os.Lstat(vscodeCopilotInstructions); !os.IsNotExist(err) {
		t.Fatalf("sync left the stale symlink: %v", err)
	}
	after := contextJSON(t, "copilot")
	if before.Startup != after.Startup {
		t.Errorf("estimate before sync = %+v, after = %+v", before.Startup, after.Startup)
	}
}

func TestExplainContext_RefusesNativeFileInOutsideParent(t *testing.T) {
	budgetProject(t, "targets: [copilot,codex]\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "short")
	runSyncOK(t)
	outside := filepath.Join(t.TempDir(), "instructions")
	if err := os.Rename(".github", outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, ".github"); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot,codex]\noutputs: {copilot: {file: COPILOT.md}}\n")
	if _, _, err := runSplit(t, "explain", "--context", "--target", "copilot"); err == nil || !strings.Contains(err.Error(), "outside the project") {
		t.Errorf("expected a refusal for the linked parent, got %v", err)
	}
}
