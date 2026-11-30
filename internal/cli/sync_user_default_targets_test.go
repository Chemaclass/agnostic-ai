package cli

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// A default user sync wrote files for every supported tool, installed or
// not, and nothing said so or how to narrow it.
func TestSyncUser_DefaultTargetsNameTheConfigThatNarrowsThem(t *testing.T) {
	_, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "AGNOSTIC_AI.md"), "# Agreements\n\n- Rule one.\n")

	_, warnings, err := runUserAgentTest("--plan")
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("note: no targets set in %s, so sync writes all %d supported tools; set targets there, or pass -t, to narrow it\n",
		homeRelative(filepath.Join(source, "agnostic-ai.yaml")), len(userTargetNames()))
	if !strings.Contains(warnings, want) {
		t.Errorf("stderr:\n%s\nwant a line:\n%s", warnings, want)
	}
}

func TestSyncUser_NamedTargetsPrintNoDefaultNote(t *testing.T) {
	_, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "AGNOSTIC_AI.md"), "# Agreements\n\n- Rule one.\n")

	for _, args := range [][]string{{"-t", "claude"}, {"--only", "claude"}} {
		_, warnings, err := runUserAgentTest(append(args, "--plan")...)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(warnings, "no targets set") {
			t.Errorf("%v printed the default note:\n%s", args, warnings)
		}
	}
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "targets: [claude]\n")
	if _, warnings, err := runUserAgentTest("--plan"); err != nil || strings.Contains(warnings, "no targets set") {
		t.Errorf("a home config with targets printed the default note (err %v):\n%s", err, warnings)
	}
}
