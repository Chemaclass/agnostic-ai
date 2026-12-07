package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

const qoderBudget = "targets: [qoder]\nlint:\n  instructions-words: 100000\n"

func qoderRule(t *testing.T, dir, name string, size int) {
	t.Helper()
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", name+".md"), "---\nname: "+name+"\n---\n"+strings.Repeat("x", size)+"\n")
}

func TestLintBudget_NamesQoderAgentsMdCapOnlyPastIt(t *testing.T) {
	dir := budgetProject(t, qoderBudget)
	qoderRule(t, dir, "small", 100)
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "AGNOSTIC_AI.md"), strings.Repeat("x", 24*1024+100)+"\n")
	out, _ := runCLI(t, "lint")
	lines := findingLines(out, "LINT011")
	if len(lines) != 1 || !strings.Contains(lines[0], "qoder") || !strings.Contains(lines[0], "24576 bytes") {
		t.Errorf("expected LINT011 naming the Qoder 24 KiB AGENTS.md cap, got:\n%s", out)
	}

	dir = budgetProject(t, qoderBudget)
	qoderRule(t, dir, "small", 100)
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "AGNOSTIC_AI.md"), strings.Repeat("x", 20*1024)+"\n")
	out, _ = runCLI(t, "lint")
	if lines := findingLines(out, "LINT011"); len(lines) != 0 {
		t.Errorf("an AGENTS.md under the cap must stay quiet, got:\n%s", out)
	}
}

func TestLintBudget_NamesQoderRuleFileCap(t *testing.T) {
	dir := budgetProject(t, qoderBudget)
	qoderRule(t, dir, "big", 8*1024+50)
	qoderRule(t, dir, "small", 100)
	out, _ := runCLI(t, "lint")
	lines := findingLines(out, "LINT011")
	if len(lines) != 1 || !strings.Contains(lines[0], filepath.Join("rules", "big.md")) || !strings.Contains(lines[0], "8192 bytes") {
		t.Errorf("expected one LINT011 naming big.md and the 8 KiB cap, got:\n%s", out)
	}
}

func TestLintBudget_NamesQoderCombinedRuleCap(t *testing.T) {
	dir := budgetProject(t, qoderBudget)
	for _, name := range []string{"a", "b", "c"} {
		qoderRule(t, dir, name, 6*1024)
	}
	out, _ := runCLI(t, "lint")
	lines := findingLines(out, "LINT011")
	if len(lines) != 1 || !strings.Contains(lines[0], "16384 bytes") || !strings.Contains(lines[0], "combined") {
		t.Errorf("expected one LINT011 naming the 16 KiB combined cap, got:\n%s", out)
	}
}

func TestLintBudget_QoderRulesUnderTheCapsStayQuiet(t *testing.T) {
	dir := budgetProject(t, qoderBudget)
	qoderRule(t, dir, "a", 6*1024)
	qoderRule(t, dir, "b", 6*1024)
	out, _ := runCLI(t, "lint")
	if lines := findingLines(out, "LINT011"); len(lines) != 0 {
		t.Errorf("rules under both caps flagged:\n%s", out)
	}
}
