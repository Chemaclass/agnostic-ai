package config_test

import (
	"os"
	"path/filepath"
	"strings"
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
	want := plain.Outputs["claude"].Settings.Env
	for name, local := range map[string]string{"override": "on-unsupported: warn\n", "empty": "", "comment only": "# nothing yet\n"} {
		if err := os.WriteFile(filepath.Join(dir, config.LocalOverrideFileName), []byte(local), 0o644); err != nil {
			t.Fatal(err)
		}
		merged, err := config.Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		got := merged.Outputs["claude"].Settings.Env
		for key, value := range want {
			if got[key] != value {
				t.Errorf("%s local file: env.%s = %q, %q without one", name, key, got[key], value)
			}
		}
	}
}

// A duplicate key in the local file must still stop the load: merging
// the two values into one slot would let the last one through unseen.
func TestLoad_LocalFileWithADuplicateKeyIsRejected(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, config.ConfigFileName), []byte("version: 1\ntargets: [claude]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, config.LocalOverrideFileName), []byte("version: 1\nversion: 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(dir); err == nil || !strings.Contains(err.Error(), config.LocalOverrideFileName) {
		t.Errorf("want an error that names the local file, got: %v", err)
	}
}
