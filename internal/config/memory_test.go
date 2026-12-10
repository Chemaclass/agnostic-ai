package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func writeConfigFiles(t *testing.T, base, local string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	if local != "" {
		if err := os.WriteFile(filepath.Join(dir, LocalOverrideFileName), []byte(local), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestLoad_ReadsPersonalMemoryFromTheLocalFile(t *testing.T) {
	cfg, err := Load(writeConfigFiles(t, "version: 1\n", "memory:\n  personal: repo\n"))
	if err != nil || !cfg.RepoPersonalMemory() {
		t.Errorf("cfg = %+v, err %v", cfg, err)
	}
}

func TestLoad_RejectsPersonalMemoryInTheSharedConfig(t *testing.T) {
	_, err := Load(writeConfigFiles(t, "version: 1\nmemory:\n  personal: checkout\n", ""))
	if err == nil || !strings.Contains(err.Error(), LocalOverrideFileName) {
		t.Errorf("err = %v, want a pointer to %s", err, LocalOverrideFileName)
	}
}

func TestLoad_RejectsAnUnknownPersonalMemoryMode(t *testing.T) {
	_, err := Load(writeConfigFiles(t, "version: 1\n", "memory:\n  personal: home\n"))
	if err == nil || !strings.Contains(err.Error(), "memory.personal") || !strings.Contains(err.Error(), LocalOverrideFileName) {
		t.Errorf("err = %v, want it to name memory.personal and %s", err, LocalOverrideFileName)
	}
}

func TestProjectGit_GivesACopyTheModeAWorktreeInherits(t *testing.T) {
	main := writeConfigFiles(t, "version: 1\n", "memory:\n  personal: repo\n")
	testutil.RunGit(t, main, "init", "-q")
	testutil.RunGit(t, main, "add", ConfigFileName)
	testutil.RunGit(t, main, "commit", "-q", "-m", "init")
	worktree := filepath.Join(t.TempDir(), "wt")
	testutil.RunGit(t, main, "worktree", "add", "-q", worktree)

	git, ok, err := ReadProjectGit(worktree)
	if err != nil || !ok || git.Personal != PersonalMemoryRepo || git.CommonDir == "" {
		t.Fatalf("ReadProjectGit = %+v, %v, %v", git, ok, err)
	}
	copyDir := writeConfigFiles(t, "version: 1\n", "")
	if cfg, err := Load(copyDir); err != nil || cfg.RepoPersonalMemory() {
		t.Fatalf("a copy without Git inherited: %+v, %v", cfg, err)
	}
	cfg, _, err := LoadWithAccess(copyDir, projectfs.Access{Git: (*gitquery.Query)(nil).WithProjectGit(copyDir, git)})
	if err != nil || !cfg.RepoPersonalMemory() {
		t.Errorf("cfg = %+v, err %v, want the inherited repo mode", cfg, err)
	}
}

func TestProjectGit_TwoCopiesHoldTheirOwnAnswers(t *testing.T) {
	answers := map[string]string{PersonalMemoryRepo: "/one/.git", PersonalMemoryCheckout: "/two/.git"}
	var loads sync.WaitGroup
	for personal, common := range answers {
		copyDir := writeConfigFiles(t, "version: 1\n", "")
		access := projectfs.Access{Git: (*gitquery.Query)(nil).WithProjectGit(copyDir, gitquery.ProjectGit{CommonDir: common, Personal: personal, PersonalFrom: common})}
		loads.Go(func() {
			cfg, sources, err := LoadWithAccess(copyDir, access)
			if err != nil || cfg.Memory.Personal != personal || !slices.Contains(sources, common) {
				t.Errorf("copy answering %s: cfg %+v, sources %v, err %v", personal, cfg, sources, err)
			}
		})
	}
	loads.Wait()
}
