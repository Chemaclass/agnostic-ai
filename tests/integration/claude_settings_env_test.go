package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const claudeEnvProject = `version: 1
targets: [claude]
outputs:
  claude:
    settings:
      env:
        BUILD: base
`

func TestClaudeSettings_RejectsNonMappingProjectEnv(t *testing.T) {
	binary := builtBinary(t)
	for _, value := range []string{`"BUILD=1"`, `["BUILD=1"]`, "false"} {
		t.Run(value, func(t *testing.T) {
			dir := t.TempDir()
			writeProjectFile(t, dir, "agnostic-ai.yaml", claudeEnvProject)
			const specPath = ".agnostic-ai/settings/build.yaml"
			writeProjectFile(t, dir, specPath, "x-claude:\n  env: "+value+"\n")

			for _, command := range []string{"validate", "lint", "sync"} {
				out, err := ellipsisCommand(t, binary, dir, command)
				if err == nil {
					t.Errorf("%s accepted a non-mapping env:\n%s", command, out)
				}
				for _, want := range []string{specPath, "x-claude.env must be a mapping"} {
					if !strings.Contains(filepath.ToSlash(out), want) {
						t.Errorf("%s did not report %q:\n%s", command, want, out)
					}
				}
			}
			for _, path := range []string{".claude", "CLAUDE.md", ".gitignore", ".agnostic-ai/AGNOSTIC_AI.md", ".agnostic-ai/.command-lock"} {
				if _, err := os.Stat(filepath.Join(dir, path)); !os.IsNotExist(err) {
					t.Errorf("%s exists after the failed sync (stat: %v)", path, err)
				}
			}
		})
	}
}

func TestClaudeSettings_ChecksTheSharedEnvForCommittedSettings(t *testing.T) {
	dir := t.TempDir()
	binary := builtBinary(t)
	writeProjectFile(t, dir, "agnostic-ai.yaml", claudeEnvProject+"gitignore:\n  enabled: true\n  commit: [claude:settings]\n")
	writeProjectFile(t, dir, ".agnostic-ai/settings/build.yaml", "x-claude:\n  env:\n    EXTRA: shared-value\n")
	writeProjectFile(t, dir, ".agnostic-ai/local/settings/build.yaml", "x-claude:\n  env: local-value\n")

	for _, command := range []string{"validate", "lint", "sync"} {
		if out, err := ellipsisCommand(t, binary, dir, command); err != nil {
			t.Errorf("%s refused a setting it excludes from committed output: %v\n%s", command, err, out)
		}
	}
	got := readProjectFile(t, dir, ".claude/settings.json")
	if !strings.Contains(got, `"EXTRA": "shared-value"`) || strings.Contains(got, "local-value") {
		t.Errorf("settings.json does not hold the shared value:\n%s", got)
	}
}

const claudeCommittedHooks = "gitignore:\n  enabled: true\n  commit: [claude:hooks]\n"

func TestClaudeSettings_KeepsLocalEnvOutWhenHooksAreCommitted(t *testing.T) {
	dir := t.TempDir()
	binary := builtBinary(t)
	writeProjectFile(t, dir, "agnostic-ai.yaml", claudeEnvProject+claudeCommittedHooks)
	writeProjectFile(t, dir, ".agnostic-ai/hooks/team.yaml", "event: PreToolUse\ncommand: echo shared-hook\n")
	writeProjectFile(t, dir, ".agnostic-ai/settings/build.yaml", "x-claude:\n  env:\n    EXTRA: shared-value\n")
	writeProjectFile(t, dir, ".agnostic-ai/local/settings/build.yaml", "x-claude:\n  env: local-value\n")

	for _, command := range []string{"validate", "lint", "sync"} {
		if out, err := ellipsisCommand(t, binary, dir, command); err != nil {
			t.Errorf("%s refused a setting it excludes from committed output: %v\n%s", command, err, out)
		}
	}
	got := readProjectFile(t, dir, ".claude/settings.json")
	if !strings.Contains(got, `"EXTRA": "shared-value"`) || !strings.Contains(got, "shared-hook") || strings.Contains(got, "local-value") {
		t.Errorf("settings.json does not hold the shared settings and hook:\n%s", got)
	}
}

func TestClaudeSettings_RefusesSharedEnvWhenHooksAreCommitted(t *testing.T) {
	dir := t.TempDir()
	binary := builtBinary(t)
	writeProjectFile(t, dir, "agnostic-ai.yaml", claudeEnvProject+claudeCommittedHooks)
	writeProjectFile(t, dir, ".agnostic-ai/hooks/team.yaml", "event: PreToolUse\ncommand: echo shared-hook\n")
	const shared = ".agnostic-ai/settings/build.yaml"
	writeProjectFile(t, dir, shared, "x-claude:\n  env: broken-value\n")
	writeProjectFile(t, dir, ".agnostic-ai/local/settings/build.yaml", "x-claude:\n  env:\n    EXTRA: local-value\n")

	for _, args := range [][]string{{"validate"}, {"lint"}, {"sync", "--check"}, {"sync", "--dry-run"}, {"sync"}} {
		out, err := ellipsisCommand(t, binary, dir, args...)
		if err == nil || !strings.Contains(filepath.ToSlash(out), shared) || !strings.Contains(out, "x-claude.env must be a mapping") {
			t.Errorf("%v did not refuse the shared env: %v\n%s", args, err, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "settings.json")); !os.IsNotExist(err) {
		t.Errorf("failed sync wrote settings.json (stat: %v)", err)
	}
}

func TestClaudeSettings_SyncsMappingProjectEnvTwice(t *testing.T) {
	dir := t.TempDir()
	binary := builtBinary(t)
	writeProjectFile(t, dir, "agnostic-ai.yaml", claudeEnvProject)
	writeProjectFile(t, dir, ".agnostic-ai/settings/first.yaml", "x-claude:\n  env: ignored-value\n")
	writeProjectFile(t, dir, ".agnostic-ai/settings/second.yaml", "x-claude:\n  env:\n    EXTRA: kept\n")
	writeProjectFile(t, dir, ".agnostic-ai/settings/third.yaml", "x-claude:\n  env: null\n")

	var first string
	for i := range 2 {
		out, err := ellipsisCommand(t, binary, dir, "sync")
		if err != nil {
			t.Fatalf("sync %d: %v\n%s", i+1, err, out)
		}
		got := readProjectFile(t, dir, ".claude/settings.json")
		if i == 0 {
			first = got
		} else if got != first {
			t.Errorf("second sync changed settings.json from %q to %q", first, got)
		}
		for _, want := range []string{`"BUILD": "base"`, `"EXTRA": "kept"`} {
			if !strings.Contains(got, want) {
				t.Errorf("settings.json is missing %q:\n%s", want, got)
			}
		}
	}
}

func TestClaudeSettings_ReportsNativeEnvMustBeAnObject(t *testing.T) {
	dir := t.TempDir()
	binary := builtBinary(t)
	writeProjectFile(t, dir, "agnostic-ai.yaml", claudeEnvProject)
	const path = ".claude/settings.json"
	const raw = `{"env":"fixture-value"}`
	writeProjectFile(t, dir, path, raw)

	out, err := ellipsisCommand(t, binary, dir, "sync")
	if err == nil {
		t.Errorf("sync accepted a non-object env in settings.json:\n%s", out)
	}
	for _, want := range []string{path, "env must be an object"} {
		if !strings.Contains(filepath.ToSlash(out), want) {
			t.Errorf("sync did not report %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "fixture-value") {
		t.Error("sync printed the invalid env value")
	}
	if got := readProjectFile(t, dir, path); got != raw {
		t.Errorf("failed sync changed settings.json: %q", got)
	}
}
