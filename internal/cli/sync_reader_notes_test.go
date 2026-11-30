package cli

import (
	"os"
	"strings"
	"testing"
)

func TestSync_ReaderNotesFollowKeptRules(t *testing.T) {
	for _, tc := range []struct{ target, mode, newline string }{
		{"codex", "-vv", "\r\n"},
		{"amp", "--json", "\n"},
		{"codex", "--json", "\n"},
	} {
		t.Run(tc.target+"/"+tc.mode, func(t *testing.T) {
			partialIsolationProject(t, partialIsolationCase{
				config: "version: 1\ntargets: [codex, amp, claude]\n",
				files:  map[string]string{".agnostic-ai/rules/no-console-log.md": overrideTSRule},
			})
			runSyncOK(t)
			withRule := strings.ReplaceAll(readFile(t, "AGENTS.md")+"\nA hand edit.\n", "\n", tc.newline)
			writeFile(t, "AGENTS.md", withRule)
			out, err := runCLI(t, "sync", "-t", tc.target, "--keep-edits", tc.mode)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, "is always loaded from") || readFile(t, "AGENTS.md") != withRule {
				t.Errorf("sync should report the rule still present in the kept file:\n%s", out)
			}
			const edited = "# Edited by hand\n"
			writeFile(t, "AGENTS.md", edited)
			out, err = runCLI(t, "sync", "-t", tc.target, "--keep-edits", tc.mode)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out, "is always loaded from") || readFile(t, "AGENTS.md") != edited {
				t.Errorf("sync should keep the edit and omit the missing rule's note:\n%s", out)
			}
			out, err = runCLI(t, "sync", "-t", tc.target, tc.mode)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, "is always loaded from") || !strings.Contains(readFile(t, "AGENTS.md"), "No console.log.") {
				t.Errorf("sync should write the rule and report its note:\n%s", out)
			}
		})
	}
}

func TestSync_ReaderNotesFollowRemovedCopilotInstructions(t *testing.T) {
	const project = "version: 1\ntargets: [codex, copilot]\n"
	for _, mode := range []string{"-vv", "--json"} {
		t.Run(mode, func(t *testing.T) {
			partialIsolationProject(t, partialIsolationCase{
				config: project,
				files:  map[string]string{vscodeSettings: "{\"chat.useAgentsMdFile\": true}\n"},
			})
			runSyncOK(t)
			writeFile(t, "agnostic-ai.yaml", project+"outputs:\n  copilot:\n    file: COPILOT.md\n")
			out, err := runCLI(t, "sync", mode)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(vscodeCopilotInstructions); !os.IsNotExist(err) {
				t.Fatalf("old Copilot instructions should be removed, got %v", err)
			}
			if strings.Contains(out, overrideVSCodeNote) {
				t.Errorf("sync reported both instructions files after removing one:\n%s", out)
			}
		})
	}
}
