package cli

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestLocalSharedOnlyKinds_AddedTargetUsesCommitKinds(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	for name, content := range map[string]string{
		"agnostic-ai.yaml":                       "version: 1\ntargets: [claude]\ngitignore:\n  enabled: true\n  commit: [hooks]\n",
		".agnostic-ai/hooks/team.yaml":           "event: PreToolUse\ncommand: echo shared-hook-probe\n",
		".agnostic-ai/local/hooks/personal.yaml": "event: PreToolUse\ncommand: echo local-hook-probe\n",
		".agnostic-ai/local/settings/model.yaml": "model: local-model-probe\n",
	} {
		testutil.WriteFile(t, filepath.FromSlash(name), content)
	}
	cfg, bundle, err := loadProject(".")
	if err != nil {
		t.Fatal(err)
	}
	cfg = cfg.WithAdditionalTargets("qwen")
	for _, target := range cfg.Targets {
		adapter, err := adapters.Resolve(target)
		if err != nil {
			t.Fatal(err)
		}
		files, err := captureEmit(adapter, bundle, cfg, adapters.DiscardNotes)
		if err != nil {
			t.Fatal(err)
		}
		settings := "." + target + "/settings.json"
		at := slices.IndexFunc(files, func(f adapters.CapturedFile) bool { return filepath.ToSlash(f.Path) == settings })
		if at < 0 {
			t.Fatalf("%s did not emit %s: %v", target, settings, files)
		}
		content := files[at].Content
		if !strings.Contains(content, "shared-hook-probe") || strings.Contains(content, "local-hook-probe") {
			t.Errorf("%s should emit only the shared hook:\n%s", settings, content)
		}
		if got, want := strings.Contains(content, "local-model-probe"), target == "qwen"; got != want {
			t.Errorf("%s carries the local model: %v, want %v:\n%s", settings, got, want, content)
		}
	}
}
