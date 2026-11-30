package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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
		if strings.Contains(line, "copilot loads") {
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

// VS Code reads only .github/copilot-instructions.md, never an
// overridden Copilot file, so turning AGENTS.md off would leave VS Code
// with no instructions: sync leaves the key alone (#4279).
func TestSync_LeavesVSCodeAGENTSMdWithACopilotFileOverride(t *testing.T) {
	for name, settings := range map[string]string{
		"no settings file": "",
		"user value false": "{\n  \"chat.useAgentsMdFile\": false\n}\n",
		"user value true":  "{\n  \"chat.useAgentsMdFile\": true\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			budgetProject(t, "targets: [copilot, codex]\noutputs:\n  copilot:\n    file: COPILOT.md\n")
			writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(20)+"\n")
			if settings != "" {
				writeFile(t, vscodeSettings, settings)
			}

			notes := syncNotes(t)
			if settings == "" {
				if _, err := os.Stat(vscodeSettings); err == nil {
					t.Errorf("%s written:\n%s", vscodeSettings, readFile(t, vscodeSettings))
				}
			} else if got := readFile(t, vscodeSettings); got != settings {
				t.Errorf("sync changed the user's settings:\n%s", got)
			}
			if hasNote(notes, "note: copilot:") {
				t.Errorf("unexpected note:\n%s", strings.Join(notes, "\n"))
			}
			runSyncOK(t, "--check")
		})
	}
}

// The native path set explicitly behaves like the default.
func TestSync_TurnsOffVSCodeAGENTSMdWithTheNativeCopilotFileSet(t *testing.T) {
	budgetProject(t, "targets: [copilot, codex]\noutputs:\n  copilot:\n    file: .github/copilot-instructions.md\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(20)+"\n")

	runSyncOK(t)
	if got := readFile(t, vscodeSettings); !strings.Contains(got, agentsMdOff) {
		t.Errorf("%s lacks %s:\n%s", vscodeSettings, agentsMdOff, got)
	}
}

// Moving Copilot's file off the native path releases the false an
// earlier sync wrote, as dropping the AGENTS.md target does.
func TestSync_MovingTheCopilotFileReleasesTheVSCodeSetting(t *testing.T) {
	budgetProject(t, "targets: [copilot, codex]\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(20)+"\n")
	writeFile(t, vscodeSettings, "{\n  \"editor.tabSize\": 2\n}\n")
	runSyncOK(t)
	if got := readFile(t, vscodeSettings); !strings.Contains(got, agentsMdOff) {
		t.Fatalf("%s lacks %s:\n%s", vscodeSettings, agentsMdOff, got)
	}

	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot, codex]\noutputs:\n  copilot:\n    file: COPILOT.md\n")
	runSyncOK(t)
	got := readFile(t, vscodeSettings)
	if strings.Contains(got, "chat.useAgentsMdFile") || !strings.Contains(got, "editor.tabSize") {
		t.Errorf("want only the user's key left:\n%s", got)
	}
}

// With Copilot moved to COPILOT.md, VS Code still loads the native
// .github/copilot-instructions.md another target writes, plus AGENTS.md.
// Copilot's budget counts those two, not COPILOT.md (#4279).
func TestLint_CountsTheNativeFilesVSCodeLoadsWithACopilotFileOverride(t *testing.T) {
	budgetProject(t, "targets: [copilot, claude, codex]\noutputs:\n  copilot:\n    file: COPILOT.md\n  claude:\n    file: .github/copilot-instructions.md\nlint:\n  instructions-words: 100\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(80)+"\n")
	runSyncOK(t)

	line := copilotBudgetLine(t)
	if !strings.Contains(line, ".github/copilot-instructions.md") || !strings.Contains(line, "AGENTS.md ") {
		t.Errorf("copilot's line lacks the two files VS Code loads:\n%s", line)
	}
	if strings.Contains(line, "COPILOT.md") {
		t.Errorf("VS Code never loads COPILOT.md:\n%s", line)
	}
}

// Off Windows a backslash is part of the file name, so sync writes a
// root file VS Code never reads and must leave the key alone.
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

// Claude's rules-file at the native path is the file VS Code chat loads
// once Copilot moves, so Copilot's budget counts its bytes (#4279).
func TestLint_CountsANativeCopilotFileAnotherTargetsRulesFileWrites(t *testing.T) {
	budgetProject(t, "targets: [copilot, claude, codex]\noutputs:\n  copilot:\n    file: COPILOT.md\n  claude:\n    rules-file: .github/copilot-instructions.md\nlint:\n  instructions-words: 100\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(40)+"\n")
	writeFile(t, ".agnostic-ai/rules/style.md", "---\ndescription: Style\ntarget: claude\n---\n"+words(60)+"\n")
	runSyncOK(t)

	line := copilotBudgetLine(t)
	if !strings.Contains(line, ".github/copilot-instructions.md") || !strings.Contains(line, "AGENTS.md ") || strings.Contains(line, "COPILOT.md") {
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

// A rules-file at the native path already holds every always-on rule, so
// the budget counts each rule once (#4279).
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

// Measuring what VS Code loads for Copilot must not run an external
// adapter binary; with one configured, the rendered entry points are the
// source.
func TestExplainContext_DoesNotRunAnExternalAdapterForCopilot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture requires a POSIX shell")
	}
	budgetProject(t, "targets: [copilot, codex, fakex]\n")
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

// A Copilot file spelled with different case counts as moved on every
// filesystem, so sync leaves the key alone and stays in step on the next
// check, with or without .github already there.
func TestSync_CaseOnlyCopilotFileCountsAsMoved(t *testing.T) {
	for name, github := range map[string]bool{"existing .github": true, "no .github yet": false} {
		t.Run(name, func(t *testing.T) {
			budgetProject(t, "targets: [copilot, codex]\noutputs:\n  copilot:\n    file: .github/Copilot-Instructions.md\n")
			writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(20)+"\n")
			if github {
				writeFile(t, ".github/CODEOWNERS", "* @team\n")
			}

			runSyncOK(t)
			if _, err := os.Stat(vscodeSettings); err == nil {
				t.Errorf("%s written:\n%s", vscodeSettings, readFile(t, vscodeSettings))
			}
			runSyncOK(t, "--check")
		})
	}
}

// With Copilot moved and no native file, VS Code chat loads only
// AGENTS.md, so Copilot's budget counts that and never COPILOT.md.
func TestLint_CountsOnlyAGENTSMdWithACopilotFileOverrideAndNoNativeFile(t *testing.T) {
	budgetProject(t, "targets: [copilot, codex]\noutputs:\n  copilot:\n    file: COPILOT.md\nlint:\n  instructions-words: 100\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", words(120)+"\n")
	runSyncOK(t)

	out, _ := runCLI(t, "lint")
	var line string
	for _, l := range findingLines(out, "LINT011") {
		if strings.Contains(l, "copilot") {
			line = l
		}
	}
	if !strings.HasPrefix(line, "LINT011 [warn] AGENTS.md:") || strings.Contains(line, "COPILOT.md") {
		t.Errorf("copilot's line should count AGENTS.md alone:\n%s", line)
	}
	out, err := runCLI(t, "explain", "--context", "--target", "copilot", "--json")
	if err != nil {
		t.Fatalf("explain --context: %v\n%s", err, out)
	}
	if strings.Contains(out, "COPILOT.md") || !strings.Contains(out, `"source": "AGENTS.md"`) {
		t.Errorf("explain --context should attribute AGENTS.md, not COPILOT.md:\n%s", out)
	}
}

// A false an earlier sync wrote goes on the next sync once Copilot moves,
// so lint and the plan already count both files VS Code then loads. A
// false the user wrote stays and keeps AGENTS.md out.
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
