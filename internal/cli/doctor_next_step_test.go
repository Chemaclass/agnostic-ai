package cli

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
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
