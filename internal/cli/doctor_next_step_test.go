package cli

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func nextStepText(in doctorNextStepInput) string {
	var out strings.Builder
	cmd := &cobra.Command{}
	cmd.SetOut(&out)
	doctorNextStep(cmd, in)
	return out.String()
}

func TestDoctorNextStep_NamesEveryCheckThatFoundSomething(t *testing.T) {
	for name, c := range map[string]struct {
		in   doctorNextStepInput
		want string
	}{
		"missing MCP command": {doctorNextStepInput{mcpCommands: 1}, "Install the MCP server commands missing from PATH"},
		"unset MCP variable":  {doctorNextStepInput{mcpEnv: 1}, "Export the variables the MCP servers read"},
		"unloadable rule":     {doctorNextStepInput{unloadableRules: 1}, "globs match no file"},
		"skill override":      {doctorNextStepInput{skillOverrides: 1}, "Review the Claude skill overrides"},
		"broken reference":    {doctorNextStepInput{brokenRefs: 1}, "Add the missing skill files"},
	} {
		got := nextStepText(c.in)
		if !strings.Contains(got, c.want) || strings.Contains(got, "All checks passed") {
			t.Errorf("%s: next step must name the finding and not claim all passed:\n%s", name, got)
		}
	}
	if got := nextStepText(doctorNextStepInput{}); !strings.Contains(got, "All checks passed. Nothing to do.") {
		t.Errorf("a clean run must say so:\n%s", got)
	}
}

func TestReportMCPCommandResolution_ChecksOnlyServersACheckedTargetStarts(t *testing.T) {
	cfg := &config.Config{Targets: []string{"claude", "codex"}}
	bundle := spec.Bundle{MCPs: []spec.Entry{{Kind: spec.KindMCP, Name: "db", Meta: map[string]any{
		"command": "no-such-binary-for-this-test", "targets": []any{"claude"},
	}}}}
	for target, want := range map[string]int{"codex": 0, "claude": 1, "": 1} {
		var out strings.Builder
		cmd := &cobra.Command{}
		cmd.SetOut(&out)
		var targets []string
		if target != "" {
			targets = []string{target}
		}
		if got := reportMCPCommandResolution(cmd, cfg, bundle, targets); got != want {
			t.Errorf("target %q: missing = %d, want %d\n%s", target, got, want, out.String())
		}
	}
}
