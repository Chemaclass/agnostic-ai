package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestPacksUpdate_CleansStaleStageWithoutLockfile(t *testing.T) {
	root := testutil.TempCwd(t)
	stage := filepath.Join(root, packsDir, ".pack-124789")
	writeFile(t, filepath.Join(stage, "new", "README"), "partial clone")
	manual := []string{
		".pack-manual-backup/README",
		".pack-012345/new/README",
		".pack-4294967296/new/README",
		".pack-124788/README",
		".pack-124787/new",
	}
	for _, path := range manual {
		writeFile(t, filepath.Join(root, packsDir, filepath.FromSlash(path)), "manual backup")
	}

	if out, err := runRoot(t, "packs", "update"); err != nil {
		t.Fatalf("packs update: %v\n%s", err, out)
	}
	if _, err := os.Stat(stage); !os.IsNotExist(err) {
		t.Errorf("stale stage remains: %v", err)
	}
	for _, path := range manual {
		if got := readFile(t, filepath.Join(root, packsDir, filepath.FromSlash(path))); got != "manual backup" {
			t.Errorf("manual backup %s = %q", path, got)
		}
	}
}

func TestPacksUpdate_RestoresKnownPreviousPack(t *testing.T) {
	root := testutil.TempCwd(t)
	stage := filepath.Join(root, packsDir, ".pack-old")
	writeFile(t, filepath.Join(stage, packStageOwnerFile), "saved-pack")
	writeFile(t, filepath.Join(stage, "previous", "rule.md"), "old rule")
	writeFile(t, filepath.Join(root, "payload", "rule.md"), "new rule")
	writeLock(t, root, packEntry{Name: "new-pack", Source: "./payload"})

	if out, err := runRoot(t, "packs", "update", "new-pack"); err != nil {
		t.Fatalf("packs update: %v\n%s", err, out)
	}
	if got := readFile(t, filepath.Join(root, packsDir, "saved-pack", "rule.md")); got != "old rule" {
		t.Errorf("restored pack = %q, want old rule", got)
	}
	if _, err := os.Stat(stage); !os.IsNotExist(err) {
		t.Errorf("restored stage remains: %v", err)
	}
}

func TestPacksUpdate_RestoresPreviousBeforeCheckingMissingLocalSource(t *testing.T) {
	root := testutil.TempCwd(t)
	stage := filepath.Join(root, packsDir, ".pack-952611")
	writeFile(t, filepath.Join(stage, packStageOwnerFile), "demo")
	writeFile(t, filepath.Join(stage, "previous", "rule.md"), "installed rule")
	writeLock(t, root, packEntry{Name: "demo", Source: "./missing"})

	if out, err := runRoot(t, "packs", "update", "demo"); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Errorf("packs update should report the missing source, got %v\n%s", err, out)
	}
	if got := readFile(t, filepath.Join(root, packsDir, "demo", "rule.md")); got != "installed rule" {
		t.Errorf("restored pack = %q, want installed rule", got)
	}
	if _, err := os.Stat(stage); !os.IsNotExist(err) {
		t.Errorf("restored stage remains: %v", err)
	}
}

func TestPacksAdd_ReportsPreviousPackWithUnknownDestination(t *testing.T) {
	root := testutil.TempCwd(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, "payload/rule.md", "new rule")
	previous := filepath.Join(packsDir, ".pack-124789", "previous")
	writeFile(t, filepath.Join(previous, "rule.md"), "old rule")

	if out, err := runRoot(t, "packs", "add", "./payload"); err == nil || !strings.Contains(err.Error(), previous) {
		t.Errorf("packs add error should name %s, got %v\n%s", previous, err, out)
	}
	if got := readFile(t, filepath.Join(root, previous, "rule.md")); got != "old rule" {
		t.Errorf("saved previous pack = %q, want old rule", got)
	}
}

func TestPacksUpdate_KeepsPreviousPackWhenDestinationExists(t *testing.T) {
	root := testutil.TempCwd(t)
	stage := filepath.Join(packsDir, ".pack-old")
	previous := filepath.Join(stage, "previous")
	writeFile(t, filepath.Join(stage, packStageOwnerFile), "saved-pack")
	writeFile(t, filepath.Join(previous, "rule.md"), "old rule")
	installed := filepath.Join(root, packsDir, "saved-pack", "rule.md")
	writeFile(t, installed, "current rule")

	if out, err := runRoot(t, "packs", "update"); err == nil || !strings.Contains(err.Error(), previous) {
		t.Errorf("packs update should report %s, got %v\n%s", previous, err, out)
	}
	if got := readFile(t, filepath.Join(previous, "rule.md")); got != "old rule" {
		t.Errorf("saved previous pack = %q, want old rule", got)
	}
	if got := readFile(t, installed); got != "current rule" {
		t.Errorf("installed pack = %q, want current rule", got)
	}
}

func TestPacksAdd_LeavesActiveStageAlone(t *testing.T) {
	root := testutil.TempCwd(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, "payload/rule.md", "new rule")
	lock, err := openProjectLock(root, "packs update")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Close() }()
	active := filepath.Join(packsDir, ".pack-active", "new", "README")
	writeFile(t, active, "clone in progress")

	if out, err := runRoot(t, "packs", "add", "./payload"); err == nil || !strings.Contains(err.Error(), "locked by agnostic-ai packs update") {
		t.Errorf("packs add should report the running command, got %v\n%s", err, out)
	}
	if got := readFile(t, active); got != "clone in progress" {
		t.Errorf("active staging file = %q", got)
	}
}

func TestInstallPack_CancellationAfterFetchKeepsInstalledPack(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	parent := t.TempDir()
	dest := filepath.Join(parent, "pack")
	writeFile(t, filepath.Join(dest, "rule.md"), "old rule")
	err := installPack(ctx, dest, func(stage string) (string, error) {
		writeFile(t, filepath.Join(stage, "rule.md"), "new rule")
		cancel()
		return "revision", nil
	}, func(string) error {
		t.Error("canceled install tried to record a revision")
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("install error = %v, want context cancellation", err)
	}
	if got := readFile(t, filepath.Join(dest, "rule.md")); got != "old rule" {
		t.Errorf("installed pack = %q, want old rule", got)
	}
	if stages, err := os.ReadDir(parent); err != nil || len(stages) != 1 {
		t.Errorf("pack parent entries = %v, %v, want only the installed pack", stages, err)
	}
}
