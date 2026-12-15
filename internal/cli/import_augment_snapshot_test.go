package cli

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

type augmentSnapshotImportHost struct {
	importer.Host
	rewrite func()
}

func (h augmentSnapshotImportHost) LoadProject(root string, options importer.ImportProjectLoad) (*config.Config, spec.Bundle, error) {
	h.rewrite()
	return h.Host.LoadProject(root, options)
}

func TestImportAugment_KeepsOneSettingsSnapshotWhenTheNativeFileChanges(t *testing.T) {
	testutil.TempCwd(t)
	const nativePath = ".augment/settings.json"
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [augment]\nbuiltins: []\n")
	writeFile(t, ".agnostic-ai/hooks/portable.yaml", "event: SessionStart\ncommand: portable-fixture\n")
	writeFile(t, nativePath, `{
	  // Preserve the order of the native-only policy.
	  "toolPermissions": [
	    {"toolName": "terminal", "permission": {"type": "deny"}, "shellInputRegex": "^first-fixture$"},
	    {"toolName": "terminal", "permission": {"type": "deny"}, "shellInputRegex": "^second-fixture$"},
	    {"toolName": "read", "permission": {"type": "allow"}},
	  ],
	  "defaultModel": "snapshot-model",
	  "mcpServers": {"fixture": {"command": "snapshot-server", "disabled": true}},
	  "hooks": {"Stop": [{"hooks": [{"type":"command","command":"snapshot-hook"}]}]},
	}`)
	cfg, err := config.Load(".")
	if err != nil {
		t.Fatal(err)
	}
	im := newCLIImporter(importTestOutput(io.Discard))
	const replacement = "{ // an editor's unfinished replacement\n"
	rewritten := false
	im.Run.Host = augmentSnapshotImportHost{Host: im.Run.Host, rewrite: func() {
		rewritten = true
		writeFile(t, nativePath, replacement)
	}}
	if err := im.ImportFromAugment(".", cfg.Sources); err != nil {
		t.Fatalf("import from the original settings snapshot: %v", err)
	}
	if !rewritten || readFile(t, nativePath) != replacement {
		t.Error("import did not leave the editor's replacement in place")
	}
	dst := cfg.Sources.Settings
	raw := readFile(t, filepath.Join(dst, "augment-native.yaml"))
	for _, marker := range []string{"snapshot-server", "snapshot-hook"} {
		if !strings.Contains(raw, marker) {
			t.Errorf("native settings did not include %s", marker)
		}
	}
	policy := readFile(t, filepath.Join(dst, "permissions-augment.yaml"))
	first, second := strings.Index(policy, "^first-fixture$"), strings.Index(policy, "^second-fixture$")
	if first < 0 || second < first || !strings.Contains(policy, "- read\n") || !strings.Contains(policy, "snapshot-model") {
		t.Errorf("policy did not preserve the native rule order, portable read rule, and model:\n%s", policy)
	}
}
