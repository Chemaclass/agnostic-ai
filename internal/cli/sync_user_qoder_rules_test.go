package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestUserRules_QoderHomeRequiresAlwaysOnRules(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "targets: [qoder]\n")
	path := filepath.Join(home, ".qoder", "AGENTS.md")
	before := "# Hand-written instructions\n"
	writeFile(t, path, before)
	rule := filepath.Join(source, "rules", "manual.md")
	for _, tc := range []struct {
		name       string
		activation string
	}{
		{"portable false", "alwaysApply: false\n"},
		{"native manual wins", "alwaysApply: true\nx-qoder:\n  trigger: manual\n"},
		{"native model decision", "x-qoder:\n  trigger: model_decision\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, rule, "---\nname: manual\n"+tc.activation+"---\nDo the isolated task.\n")
			for _, cmd := range []string{"lint", "validate"} {
				out, _, err := runUserCheck(cmd)
				if err == nil || !strings.Contains(out, rule) || !strings.Contains(out, "unconditionally") {
					t.Errorf("%s = %v, %q, want the conditional rule error", cmd, err, out)
				}
			}
			for _, args := range [][]string{nil, {"--check"}} {
				if _, _, err := runUserAgentTest(args...); err == nil || !strings.Contains(err.Error(), "unconditionally") {
					t.Errorf("sync %v = %v, want the conditional rule error", args, err)
				}
			}
			if got := readFile(t, path); got != before {
				t.Errorf("rejected rule changed instructions: %q, want %q", got, before)
			}
		})
	}

	writeFile(t, rule, "---\nname: manual\nalwaysApply: false\nx-qoder:\n  trigger: always_on\n---\nDo the isolated task.\n")
	for _, cmd := range []string{"lint", "validate"} {
		if out, _, err := runUserCheck(cmd); err != nil {
			t.Errorf("%s = %v, %q", cmd, err, out)
		}
	}
	if _, _, err := runUserAgentTest(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); !strings.Contains(got, "Do the isolated task.") {
		t.Errorf("always-on rule missing from %s:\n%s", path, got)
	}
	if _, _, err := runUserAgentTest("--check"); err != nil {
		t.Fatal(err)
	}

	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "targets: [codex]\n")
	writeFile(t, rule, "---\nname: manual\nalwaysApply: false\nx-qoder:\n  trigger: manual\n---\nExisting Codex behavior.\n")
	if _, _, err := runUserAgentTest(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(home, ".codex", "AGENTS.md")); !strings.Contains(got, "Existing Codex behavior.") {
		t.Errorf("Qoder activation affected Codex:\n%s", got)
	}
}
