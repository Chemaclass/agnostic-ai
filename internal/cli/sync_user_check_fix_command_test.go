package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// A Claude-only check suggested plain `sync --scope user`, which can
// write every tool's home config. The suggestion keeps the selection.
func TestSyncUserCheck_SuggestsAWriteOfTheTargetsItChecked(t *testing.T) {
	for _, sel := range [][]string{{"--only", "claude"}, {"-t", "claude"}} {
		t.Run(strings.Join(sel, " "), func(t *testing.T) {
			_, source := syncedUserSkillAndRules(t)
			writeFile(t, filepath.Join(source, "AGNOSTIC_AI.md"), "# Agreements\n\n- Rule two.\n")
			fix := "agnostic-ai sync --scope user " + strings.Join(sel, " ")

			out, warnings, err := runUserAgentTest(append(sel, "--check")...)
			if err == nil {
				t.Fatalf("--check passed on drift:\n%s", out)
			}
			if want := "    1 file out of date (run `" + fix + "` to update):\n"; !strings.Contains(out, want) {
				t.Errorf("human report lacks %q:\n%s", want, out)
			}
			if want := "to reconcile, run: " + fix + "\n"; warnings != want {
				t.Errorf("stderr = %q, want %q", warnings, want)
			}

			out, _, err = runUserAgentTest(append(sel, "--check", "--format", "github")...)
			if err == nil {
				t.Fatalf("--check --format github passed on drift:\n%s", out)
			}
			if want := " drifted from specs; run " + fix + " to reconcile\n"; !strings.HasSuffix(out, want) {
				t.Errorf("annotation does not end in %q:\n%s", want, out)
			}
		})
	}
}
