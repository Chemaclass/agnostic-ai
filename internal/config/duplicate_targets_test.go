package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLoad_ATargetListedTwiceIsOneTarget(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte("version: 1\ntargets: [claude, cursor, claude]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"claude", "cursor"}; !slices.Equal(cfg.Targets, want) {
		t.Errorf("Targets = %v, want %v", cfg.Targets, want)
	}
}

func TestLoad_AnEmptyTargetListStaysAList(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte("version: 1\ntargets: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Targets == nil || len(cfg.Targets) != 0 {
		t.Errorf("Targets = %#v, want an empty list that is not nil", cfg.Targets)
	}
}
