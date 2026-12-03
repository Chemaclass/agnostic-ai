package config_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

func writeConfig(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"),
		[]byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readConfig(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "agnostic-ai.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestPersistTargets_ReplacesExistingBlock(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, "version: 1\n\ntargets:\n  - claude\n  - codex\n  - gemini\n\non-unsupported: warn\n")

	if err := config.PersistTargets(dir, []string{"claude", "cursor"}); err != nil {
		t.Fatal(err)
	}

	got := readConfig(t, dir)
	want := "version: 1\n\ntargets:\n  - claude\n  - cursor\n\non-unsupported: warn\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestPersistTargets_AppendsWhenAbsent(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, "version: 1\n")

	if err := config.PersistTargets(dir, []string{"claude", "codex"}); err != nil {
		t.Fatal(err)
	}

	got := readConfig(t, dir)
	if !strings.Contains(got, "targets:\n  - claude\n  - codex\n") {
		t.Errorf("expected appended targets block, got:\n%s", got)
	}
}

func TestPersistTargets_PreservesOtherKeysAndComments(t *testing.T) {
	dir := t.TempDir()
	initial := `# yaml-language-server: $schema=https://example.com/schema.json
version: 1

sources:
  agents: agents

# AI CLIs to emit
targets:
  - claude
  - codex
  - gemini
  - cursor

on-unsupported: warn
`
	writeConfig(t, dir, initial)

	if err := config.PersistTargets(dir, []string{"claude"}); err != nil {
		t.Fatal(err)
	}

	got := readConfig(t, dir)
	for _, want := range []string{
		"# yaml-language-server",
		"sources:",
		"  agents: agents",
		"# AI CLIs to emit",
		"on-unsupported: warn",
		"targets:\n  - claude\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "- codex") {
		t.Errorf("stale target survived:\n%s", got)
	}
}

func TestPersistTargets_HandlesEmptyList(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, "version: 1\ntargets:\n  - claude\n  - codex\n")

	if err := config.PersistTargets(dir, []string{}); err != nil {
		t.Fatal(err)
	}

	got := readConfig(t, dir)
	if strings.Contains(got, "- claude") || strings.Contains(got, "- codex") {
		t.Errorf("expected empty targets, got:\n%s", got)
	}
}

func TestPersistTargets_MissingFile(t *testing.T) {
	dir := t.TempDir()
	err := config.PersistTargets(dir, []string{"claude"})
	if err == nil {
		t.Error("expected error when config file missing")
	}
}

func TestPersistTargets_Layouts(t *testing.T) {
	cases := []struct {
		name    string
		initial string
		targets []string
		want    string
	}{
		{
			name:    "items at column 0",
			initial: "version: 1\ntargets:\n- claude\n- cursor\non-unsupported: warn\n",
			targets: []string{"claude", "codex"},
			want:    "version: 1\ntargets:\n  - claude\n  - codex\non-unsupported: warn\n",
		},
		{
			name:    "two-space items",
			initial: "version: 1\ntargets:\n  - claude\n  - cursor\non-unsupported: warn\n",
			targets: []string{"claude", "codex"},
			want:    "version: 1\ntargets:\n  - claude\n  - codex\non-unsupported: warn\n",
		},
		{
			name:    "four-space items",
			initial: "version: 1\ntargets:\n    - claude\n    - cursor\non-unsupported: warn\n",
			targets: []string{"claude", "codex"},
			want:    "version: 1\ntargets:\n  - claude\n  - codex\non-unsupported: warn\n",
		},
		{
			name:    "flow style",
			initial: "version: 1\ntargets: [claude, cursor]\non-unsupported: warn\n",
			targets: []string{"claude", "codex"},
			want:    "version: 1\ntargets:\n  - claude\n  - codex\non-unsupported: warn\n",
		},
		{
			name:    "multi-line flow style",
			initial: "version: 1\ntargets: [\n  claude,\n  cursor\n]\non-unsupported: warn\n",
			targets: []string{"claude", "codex"},
			want:    "version: 1\ntargets:\n  - claude\n  - codex\non-unsupported: warn\n",
		},
		{
			name:    "comment inside the block",
			initial: "version: 1\ntargets:\n  # keep cursor off\n  - claude\n  - cursor\n# about warnings\non-unsupported: warn\n",
			targets: []string{"claude", "codex"},
			want:    "version: 1\ntargets:\n  - claude\n  - codex\n# about warnings\non-unsupported: warn\n",
		},
		{
			name:    "comment between items",
			initial: "version: 1\ntargets:\n  - claude\n  # cursor is gone\n  - cursor\non-unsupported: warn\n",
			targets: []string{"claude"},
			want:    "version: 1\ntargets:\n  - claude\non-unsupported: warn\n",
		},
		{
			name:    "trailing comment on an item",
			initial: "version: 1\ntargets:\n  - claude # main\n  - cursor # extra\non-unsupported: warn\n",
			targets: []string{"claude", "codex"},
			want:    "version: 1\ntargets:\n  - claude\n  - codex\non-unsupported: warn\n",
		},
		{
			name:    "empty list",
			initial: "version: 1\ntargets: []\non-unsupported: warn\n",
			targets: []string{"claude"},
			want:    "version: 1\ntargets:\n  - claude\non-unsupported: warn\n",
		},
		{
			name:    "key without value",
			initial: "version: 1\ntargets:\non-unsupported: warn\n",
			targets: []string{"claude"},
			want:    "version: 1\ntargets:\n  - claude\non-unsupported: warn\n",
		},
		{
			name:    "last key without trailing newline",
			initial: "version: 1\ntargets:\n- claude\n- cursor",
			targets: []string{"claude", "codex"},
			want:    "version: 1\ntargets:\n  - claude\n  - codex",
		},
		{
			name:    "last key with a trailing comment",
			initial: "version: 1\ntargets:\n  - claude\n# end\n",
			targets: []string{"codex"},
			want:    "version: 1\ntargets:\n  - codex\n# end\n",
		},
		{
			name:    "CRLF line endings",
			initial: "version: 1\r\ntargets:\r\n- claude\r\n- cursor\r\non-unsupported: warn\r\n",
			targets: []string{"claude", "codex"},
			want:    "version: 1\r\ntargets:\r\n  - claude\r\n  - codex\r\non-unsupported: warn\r\n",
		},
		{
			name:    "CRLF without trailing newline",
			initial: "version: 1\r\ntargets:\r\n- claude",
			targets: []string{"claude", "codex"},
			want:    "version: 1\r\ntargets:\r\n  - claude\r\n  - codex",
		},
		{
			name:    "nested targets key is not touched",
			initial: "version: 1\nsources:\n  targets:\n    - nested\ntargets:\n- claude\n",
			targets: []string{"codex"},
			want:    "version: 1\nsources:\n  targets:\n    - nested\ntargets:\n  - codex\n",
		},
		{
			name:    "only a nested targets key",
			initial: "version: 1\nsources:\n  targets:\n    - nested\n",
			targets: []string{"codex"},
			want:    "version: 1\nsources:\n  targets:\n    - nested\n\ntargets:\n  - codex\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, tc.initial)

			if err := config.PersistTargets(dir, tc.targets); err != nil {
				t.Fatal(err)
			}

			if got := readConfig(t, dir); got != tc.want {
				t.Errorf("got %q\nwant %q", got, tc.want)
			}
			var parsed struct {
				Targets []string `yaml:"targets"`
			}
			if err := yaml.Unmarshal([]byte(readConfig(t, dir)), &parsed); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(parsed.Targets, tc.targets) {
				t.Errorf("targets = %v, want %v", parsed.Targets, tc.targets)
			}
		})
	}
}

func TestPersistTargets_LoadsAfterRewrite(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, "version: 1\ntargets:\n- claude\n- cursor\n")

	if err := config.PersistTargets(dir, []string{"claude", "codex"}); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Targets, []string{"claude", "codex"}) {
		t.Errorf("targets = %v", cfg.Targets)
	}
}

func TestPersistTargets_RefusesUnprovableRewrite(t *testing.T) {
	for name, initial := range map[string]string{
		"anchored list":  "version: 1\ntargets: &t\n  - claude\n",
		"alias":          "version: 1\nbase: &t [claude]\ntargets: *t\n",
		"duplicate keys": "version: 1\ntargets: [claude]\ntargets: [codex]\n",
		"string value":   "version: 1\ntargets: claude\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfig(t, dir, initial)

			err := config.PersistTargets(dir, []string{"codex"})

			if err == nil || !strings.Contains(err.Error(), "agnostic-ai.yaml") || !strings.Contains(err.Error(), "[codex]") {
				t.Fatalf("error should name the file and the list, got %v", err)
			}
			if got := readConfig(t, dir); got != initial {
				t.Errorf("file changed:\n%s", got)
			}
		})
	}
}
