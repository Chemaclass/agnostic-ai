package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

func TestValidateConfigTargets_FlagsAMisspelledToolUnderOutputs(t *testing.T) {
	cfg := &config.Config{Targets: []string{"claude"}, Outputs: map[string]config.Output{"cusor": {}}}
	err := validateConfigTargets(cfg, "agnostic-ai.yaml")
	if err == nil || !strings.Contains(err.Error(), `outputs: unknown target "cusor" (did you mean cursor?)`) {
		t.Errorf("err = %v, want the misspelled tool named", err)
	}
	for name, outputs := range map[string]map[string]config.Output{
		"a tool that is not a target here": {"cursor": {}},
		"a name near no tool":              {"my-own-adapter": {}},
	} {
		cfg := &config.Config{Targets: []string{"claude"}, Outputs: outputs}
		if err := validateConfigTargets(cfg, "agnostic-ai.yaml"); err != nil {
			t.Errorf("%s: unexpected error %v", name, err)
		}
	}
}
