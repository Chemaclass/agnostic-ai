package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLint_ReportsInvalidMCPCommandCandidates(t *testing.T) {
	dir := budgetProject(t, "targets: [claude]\n")
	tests := []struct{ name, fields, want string }{
		{"both", "command: already-set\ncommand-candidates: [{command: fallback}]\n", "set either"},
		{"empty", "command-candidates: []\n", "non-empty list"},
		{"missing-command", "command-candidates: [{args: [mcp]}]\n", "command` must be non-empty text"},
		{"early-fallback", "command-candidates: [{command: fallback}, {command: ./nested/tool}]\n", "last entry"},
		{"parent-command", "command-candidates: [{command: ./tools/../server}]\n", "command` must be"},
		{"absolute-command", "command-candidates: [{command: /usr/bin/tool}]\n", "command` must be"},
		{"parent-condition", "command-candidates: [{command: php, when-exists: ../phel.phar}]\n", "when-exists` must be"},
		{"absolute-condition", "command-candidates: [{command: php, when-exists: 'C:\\phel.phar'}]\n", "when-exists` must be"},
	}
	for _, tc := range tests {
		writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", tc.name+".yaml"), tc.fields)
	}
	out, err := runCLI(t, "lint")
	if err == nil {
		t.Errorf("lint should fail on invalid candidate syntax:\n%s", out)
	}
	lines := findingLines(out, "LINT071")
	if len(lines) != len(tests) {
		t.Errorf("got %d LINT071 findings, want %d:\n%s", len(lines), len(tests), out)
	}
	for _, tc := range tests {
		found := false
		for _, line := range lines {
			if strings.Contains(line, tc.name+".yaml") && strings.Contains(line, tc.want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("no LINT071 finding for %s naming %q:\n%s", tc.name, tc.want, out)
		}
	}
}

func TestLint_ChecksACommandCandidateDeclarationHiddenByProjectOverride(t *testing.T) {
	dir := budgetProject(t, "targets: [claude]\n")
	writeFile(t, filepath.Join(dir, "agnostic.packs.lock"), "version: 1\npacks: [{name: demo, source: demo}]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "packs", "demo", "mcps", "server.yaml"), "command-candidates: []\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "server.yaml"), "command: works\n")
	out, err := runCLI(t, "lint")
	lines := findingLines(filepath.ToSlash(out), "LINT071")
	if err == nil || len(lines) != 1 || !strings.Contains(lines[0], ".agnostic-ai/packs/demo/mcps/server.yaml") {
		t.Errorf("lint should report invalid pack source beyond the effective project server: %v\n%s", err, out)
	}
}

func TestLintUser_MCPCommandCandidatesRequireAProject(t *testing.T) {
	_, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "demo.yaml"), "command-candidates: [{command: demo}]\n")

	out, _, err := runUserCheck("lint")
	lines := findingLines(out, "LINT071")
	if err == nil || len(lines) != 1 || !strings.Contains(lines[0], "applies to project specs") {
		t.Errorf("user lint should refuse candidate lists: %v\n%s", err, out)
	}
}

func TestLint_ChecksSourceFieldsWhenNoMCPCommandCandidateMatches(t *testing.T) {
	dir := budgetProject(t, "targets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "server.yaml"), `command-candidates: [{command: ./missing}]
roots: [not-a-mapping]
env: {MODE: plain}
x-amp: {timeout: .nan}
`)
	out, err := runCLI(t, "lint")
	if err == nil {
		t.Errorf("lint should fail on malformed source fields:\n%s", out)
	}
	for _, code := range []string{"LINT027", "LINT035", "LINT060"} {
		lines := findingLines(out, code)
		if len(lines) != 1 || !strings.Contains(lines[0], "server.yaml") {
			t.Errorf("want one %s for the unavailable server spec:\n%s", code, out)
		}
	}
}
