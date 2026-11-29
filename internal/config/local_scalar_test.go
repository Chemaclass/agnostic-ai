package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// With a local file present the base config went through an untyped map
// and back, which read an unquoted `0.90` as the number 0.9. The same
// project must load the same values with and without a local file.
func TestLoad_LocalFileDoesNotChangeBaseScalars(t *testing.T) {
	dir := t.TempDir()
	base := "version: 1\ntargets: [claude]\noutputs:\n  claude:\n    settings:\n      env:\n        BUILD: 1.10\n        MODE: 010\n        BIG: 12345678901234567890\n"
	if err := os.WriteFile(filepath.Join(dir, config.ConfigFileName), []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	plain, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, config.LocalOverrideFileName), []byte("on-unsupported: warn\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	merged, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	want, got := plain.Outputs["claude"].Settings.Env, merged.Outputs["claude"].Settings.Env
	for key, value := range want {
		if got[key] != value {
			t.Errorf("env.%s = %q with a local file, %q without", key, got[key], value)
		}
	}
}
