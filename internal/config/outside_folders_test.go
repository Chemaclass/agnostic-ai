package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

func TestLoad_RefusesOutsideFoldersInTheSharedConfig(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ConfigFileName), []byte("version: 1\nsync:\n  allow-outside-folders: [../x]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(root)
	if err == nil || !strings.Contains(err.Error(), projectfs.OutsideFoldersKey+" is personal") {
		t.Fatalf("want the key refused in the shared config, got %v", err)
	}

	if err := os.WriteFile(filepath.Join(root, ConfigFileName), []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, LocalOverrideFileName), []byte("sync:\n  allow-outside-folders: [../x]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.WriteFile(filepath.Join(root, LocalOverrideFileName), []byte("sync:\n  allow-outside-folders: [~/specs]\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(root); err != nil {
			t.Fatalf("want a ~ entry in the local file, which counts for nothing, to load, got %v", err)
		}
	}()
	if got := cfg.Sync.AllowOutsideFolders; len(got) != 1 || got[0] != "../x" {
		t.Fatalf("allow-outside-folders = %v", got)
	}
}
