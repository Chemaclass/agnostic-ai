//go:build unix

package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestExplainWhyAndCleanup_ANameWithControlsIsQuotedInTheText(t *testing.T) {
	for name, args := range map[string][]string{
		"explain rule":         {"explain", "rules/" + hostileFullName + ".md"},
		"explain skill":        {"explain", "skills/" + hostileFullName},
		"explain rule layers":  {"explain", "rules/" + hostileFullName + ".md", "--layers"},
		"explain skill layers": {"explain", "skills/" + hostileFullName, "--layers"},
		"explain file":         {"explain", "--file", "a.go", "--target", "claude"},
		"explain file named":   {"explain", "--file", hostileFullName + ".go", "--target", "claude"},
		"explain context":      {"explain", "--context", "--target", "claude"},
		"why rule":             {"why", ".claude/rules/" + hostileFullName + ".md"},
		"why skill":            {"why", ".claude/skills/" + hostileFullName + "/SKILL.md"},
		"render":               {"render", "rules/" + hostileFullName + ".md"},
		"compare":              {"compare", "claude", "codex"},
	} {
		t.Run(name, func(t *testing.T) {
			hostilePackProject(t)
			if out, err := runCLI(t, "sync"); err != nil {
				t.Fatalf("sync: %v\n%s", err, out)
			}

			out, err := runCLI(t, args...)
			if err != nil {
				t.Fatalf("%v: %v\n%s", args, err, out)
			}

			wantQuotedName(t, strings.Join(args, " "), out)
		})
	}
}

func TestCleanup_ABackupPathWithControlsIsQuotedInTheDryRun(t *testing.T) {
	root := hostilePackProject(t)
	if out, err := runCLI(t, "sync", "--backup"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	writeFile(t, filepath.Join(root, ".claude", "rules", hostileFullName+".md.bak"), "old\n")

	out, err := runCLI(t, "cleanup", "--backups", "--dry-run")
	if err != nil {
		t.Fatalf("cleanup: %v\n%s", err, out)
	}

	wantQuotedName(t, "cleanup --backups --dry-run", out)
}
