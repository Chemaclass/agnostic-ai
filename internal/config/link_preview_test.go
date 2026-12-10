package config

import (
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestLoadWithAccess_RemapsAbsoluteOutputsForEachPreview(t *testing.T) {
	original := t.TempDir()
	firstCopy, secondCopy := t.TempDir(), t.TempDir()
	path := filepath.Join(original, "CLAUDE.md")
	data, err := yaml.Marshal(Config{
		Version: 1,
		Targets: []string{"claude"},
		Outputs: map[string]Output{"claude": {RulesFile: path}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{firstCopy, secondCopy} {
		testutil.WriteFile(t, filepath.Join(root, ConfigFileName), string(data))
	}

	for _, copyRoot := range []string{firstCopy, secondCopy} {
		access := (projectfs.Access{}).WithPreviewCopies(map[string]string{copyRoot: original})
		cfg, _, err := LoadWithAccess(copyRoot, access)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := cfg.Outputs["claude"].RulesFile, filepath.Join(copyRoot, "CLAUDE.md"); got != want {
			t.Errorf("preview output = %q, want %q", got, want)
		}
	}
	cfg, err := Load(firstCopy)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Outputs["claude"].RulesFile; got != path {
		t.Errorf("ordinary output = %q, want %q", got, path)
	}
}
