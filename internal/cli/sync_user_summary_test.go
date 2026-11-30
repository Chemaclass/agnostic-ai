package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// The user sync summary said the same thing whether it wrote four files
// or none.
func TestSyncUser_SummaryCountsChangedFilesThenSaysUpToDate(t *testing.T) {
	_, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "AGNOSTIC_AI.md"), "# Agreements\n\n- Rule one.\n")
	writeFile(t, filepath.Join(source, "skills", "mine", "SKILL.md"), "---\nname: mine\ndescription: My skill\n---\nDo it.\n")

	out, _, err := runUserAgentTest("--only", "claude,codex")
	if err != nil {
		t.Fatal(err)
	}
	if want := "Synced user configuration to 2 targets. 4 created.\n"; out != want {
		t.Errorf("first run:\n%s\nwant:\n%s", out, want)
	}

	out, _, err = runUserAgentTest("--only", "claude,codex")
	if err != nil {
		t.Fatal(err)
	}
	if want := "Synced user configuration to 2 targets. All files up to date.\n"; out != want {
		t.Errorf("second run:\n%s\nwant:\n%s", out, want)
	}

	writeFile(t, filepath.Join(source, "AGNOSTIC_AI.md"), "# Agreements\n\n- Rule two.\n")
	out, _, err = runUserAgentTest("--only", "claude,codex", "-v")
	if err != nil {
		t.Fatal(err)
	}
	want := "  ~ ~/.claude/CLAUDE.md\n" +
		"  ~ ~/.codex/AGENTS.md\n" +
		"Synced user configuration to 2 targets. 2 updated.\n"
	if out != want {
		t.Errorf("-v run:\n%s\nwant:\n%s", out, want)
	}
}

func TestSyncUser_EmptyHomeSaysNoUserSpecs(t *testing.T) {
	_, source := userAgentTestHome(t)

	out, warnings, err := runUserAgentTest("--only", "claude")
	if err != nil {
		t.Fatal(err)
	}
	if want := "Synced user configuration to 1 target. All files up to date.\n"; out != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", out, want)
	}
	if !strings.Contains(warnings, "no user specs found in "+source+". ") {
		t.Errorf("stderr has no empty-home hint:\n%s", warnings)
	}
}
