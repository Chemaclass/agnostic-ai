package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestLintMCPCommandList_FollowsTargetSupport(t *testing.T) {
	tests := []struct {
		name     string
		targets  []string
		limit    string
		severity lintSeverity
		message  string
	}{
		{name: "vibe", targets: []string{"vibe"}},
		{name: "text-only", targets: []string{"gemini", "copilot"}, severity: lintError, message: "as text and its arguments under `args:`"},
		{name: "mixed", targets: []string{"vibe", "gemini", "copilot", "aider"}, severity: lintWarn, message: "copilot, gemini cannot use the list"},
		{name: "scoped", targets: []string{"vibe", "gemini"}, limit: "vibe"},
		{name: "outside-vibe", targets: []string{"vibe", "gemini"}, limit: "gemini", severity: lintError, message: "as text and its arguments under `args:`"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			entry := mcpEntry(t, "name: list-server\ntype: stdio\ncommand: [echo, serve]\n")
			if tc.limit != "" {
				entry.Meta["target"] = tc.limit
			}
			var lint008 []lintFinding
			for _, finding := range collectLintFindings(tc.targets, targetsSupportingKind, spec.NewBundle([]spec.Entry{entry})) {
				if finding.Code == "LINT008" {
					lint008 = append(lint008, finding)
				}
			}
			if tc.message == "" {
				if len(lint008) != 0 {
					t.Errorf("unexpected LINT008 findings: %v", lint008)
				}
				return
			}
			if len(lint008) != 1 || lint008[0].Severity != tc.severity || !strings.Contains(lint008[0].Message, tc.message) {
				t.Errorf("LINT008 findings = %v, want %s containing %q", lint008, tc.severity, tc.message)
			}
		})
	}
}

func TestLintMCPCommandList_RejectsMalformedListsOnVibe(t *testing.T) {
	for _, value := range []string{"[]", `[" ", serve]`, "[echo, 123]"} {
		entry := mcpEntry(t, "name: list-server\ncommand: "+value+"\n")
		findings := lintMCPMissingRequiredField([]spec.Entry{entry}, "vibe")
		if len(findings) != 1 || findings[0].Code != "LINT008" || findings[0].Severity != lintError {
			t.Errorf("command %s has findings %v, want a LINT008 error", value, findings)
		}
	}
}

func TestLintMCPCommandList_ReportsPiRefusalWithVibe(t *testing.T) {
	dir := budgetProject(t, "targets: [vibe, pi]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "list-server.yaml"), "command: [echo, serve]\n")
	out, err := runCLI(t, "lint")
	if err == nil {
		t.Errorf("lint should report Pi's refusal:\n%s", out)
	}
	findings := findingLines(out, "LINT008")
	if len(findings) != 1 || !strings.Contains(findings[0], "pi cannot use the list") || !strings.Contains(findings[0], "[error]") {
		t.Errorf("want LINT008 for Pi's command form, got %v", findings)
	}
	if out, err := runCLI(t, "sync"); err == nil || !strings.Contains(err.Error(), "a command or URL is required") {
		t.Errorf("sync should refuse the array for Pi: %v\n%s", err, out)
	}
}
