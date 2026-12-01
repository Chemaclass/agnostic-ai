package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// A settings key set outside agnostic-ai stops the user sync, yet the
// check called the file out of date and suggested the plain sync that
// stops on it.
func TestSyncUserCheck_SettingsConflictIsBlockedWithItsAdvice(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "settings", "defaults.yaml"), "model:\n  codex: gpt-6-luna\n")
	writeFile(t, filepath.Join(source, "AGNOSTIC_AI.md"), "# Agreements\n\n- Rule one.\n")
	config := filepath.Join(home, ".codex", "config.toml")
	writeFile(t, config, "model = \"gpt-6-sol\"\n")
	fix := "agnostic-ai sync --scope user --only codex"

	out, warnings, err := runUserAgentTest("--only", "codex", "--check")
	if err == nil {
		t.Fatalf("--check passed:\n%s", out)
	}
	lines := strings.Split(out, "\n")
	if len(lines) < 6 {
		t.Fatalf("short report:\n%s", out)
	}
	for i, want := range []string{
		"✗ user configuration: drift",
		"    1 file with a value set outside agnostic-ai (sync stops on it; rerun with --backup to overwrite and keep a .bak copy):",
		`      - ~/.codex/config.toml: model is "gpt-6-sol", set outside agnostic-ai, and sync writes "gpt-6-luna"; `,
		"    1 file missing (run `" + fix + "` to create, once nothing above stops sync):",
		"      - ~/.codex/AGENTS.md",
	} {
		if !strings.HasPrefix(lines[i], want) || i != 2 && lines[i] != want {
			t.Errorf("line %d = %q, want %q", i, lines[i], want)
		}
	}
	if want := "to reconcile, settle each file above that stops sync, then run: " + fix + "\n"; warnings != want {
		t.Errorf("stderr = %q, want %q", warnings, want)
	}

	out, _, err = runUserAgentTest("--only", "codex", "--check", "--format", "github")
	if err == nil {
		t.Fatalf("--check --format github passed:\n%s", out)
	}
	p := filepath.ToSlash(config)
	agents := filepath.ToSlash(filepath.Join(home, ".codex", "AGENTS.md"))
	gh := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(gh) != 2 {
		t.Fatalf("want two annotations:\n%s", out)
	}
	if want := "::error file=" + githubProp(p) + "::" + p + ` is blocked: model is "gpt-6-sol", set outside agnostic-ai`; !strings.HasPrefix(gh[0], want) ||
		!strings.HasSuffix(gh[0], "; or run "+fix+" --backup to overwrite and keep a .bak copy") {
		t.Errorf("blocked annotation = %q", gh[0])
	}
	if want := "::error file=" + githubProp(agents) + "::" + agents + " is missing; run " + fix + " to generate it, once nothing else stops sync"; gh[1] != want {
		t.Errorf("missing annotation = %q, want %q", gh[1], want)
	}

	// The advice works: --backup settles the run, and the check passes.
	if _, warnings, err := runUserAgentTest("--only", "codex", "--backup"); err != nil {
		t.Fatalf("sync --backup: %v\n%s", err, warnings)
	}
	if out, _, err := runUserAgentTest("--only", "codex", "--check"); err != nil {
		t.Errorf("check after the advice: %v\n%s", err, out)
	}
}
