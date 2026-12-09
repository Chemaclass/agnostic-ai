package cli

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/pflag"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Regression for #390: cleanup removes only the `.bak` backups sync wrote
// (emitted target files + entry-point files), never unrelated user `.bak`
// files. setupFixture configures the default targets, so CLAUDE.md and
// .claude/rules/r1.md are in the emitted set; important.bak is not.
func TestRunCleanupBackups_RemovesOnlySyncBackups(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	syncBak := []string{"CLAUDE.md.bak", ".claude/rules/r1.md.bak"}
	userBak := []string{"important.bak", "docs/notes.bak"}
	for _, p := range append(append([]string{}, syncBak...), userBak...) {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := runCleanupBackups(".", false); err != nil {
		t.Fatal(err)
	}

	for _, p := range syncBak {
		if _, err := os.Stat(filepath.Join(dir, p)); !os.IsNotExist(err) {
			t.Errorf("expected sync backup %s removed: %v", p, err)
		}
	}
	for _, p := range userBak {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("unrelated backup %s must survive: %v", p, err)
		}
	}
}

func TestRunCleanupBackups_DryRunListsButDoesNotDelete(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	path := filepath.Join(dir, "CLAUDE.md.bak")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runCleanupBackups(".", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("dry-run should not delete: %v", err)
	}
}

// TestCleanupCmd_BareInvocationRemovesBakFiles regresses #219: bare
// `agnostic-ai cleanup` must run the default mode without erroring.
func TestCleanupCmd_BareInvocationRemovesBakFiles(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	path := filepath.Join(dir, "CLAUDE.md.bak")
	if err := os.WriteFile(path, []byte("backup"), 0o644); err != nil {
		t.Fatal(err)
	}

	root := NewRootCmd("test")
	root.SetArgs([]string{"cleanup"})
	if err := root.Execute(); err != nil {
		t.Fatalf("bare cleanup should succeed, got: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected .bak removed by bare cleanup, err=%v", err)
	}
}

// Regression for #4204: a backup sync --backup wrote outlives its output
// once the spec is removed. cleanup must still remove it.
func TestCleanup_RemovesBackupOfRemovedOutput(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	specPath := filepath.Join(dir, ".agnostic-ai", "rules", "b.md")
	out := filepath.Join(dir, ".claude", "rules", "b.md")
	bak := out + ".bak"
	unrelated := filepath.Join(dir, "notes.txt.bak")
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(specPath, "---\ndescription: b\n---\nRule B.\n")
	if err := runSync(t); err != nil {
		t.Fatal(err)
	}
	write(out, "a hand edit\n")
	write(specPath, "---\ndescription: b\n---\nRule B2.\n")
	if err := runSync(t, "--backup"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(specPath); err != nil {
		t.Fatal(err)
	}
	if err := runSync(t); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bak); err != nil {
		t.Fatalf("setup: sync should keep the backup of the removed output: %v", err)
	}
	write(unrelated, "mine\n")

	var listed bytes.Buffer
	prev := logOut
	logOut = &listed
	err := runCleanupBackups(".", true)
	logOut = prev
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(listed.String(), ".claude/rules/b.md.bak") {
		t.Errorf("dry-run should list the backup of the removed output, got:\n%s", listed.String())
	}
	if _, err := os.Stat(bak); err != nil {
		t.Errorf("dry-run should not delete: %v", err)
	}

	root := NewRootCmd("test")
	root.SetArgs([]string{"cleanup"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bak); !os.IsNotExist(err) {
		t.Errorf("expected the backup of the removed output gone, err=%v", err)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Errorf("unrelated backup must survive: %v", err)
	}
}

// Regression for #4204: pflag reads a back-quoted word in a usage string
// as the name of the flag's value, and --backups takes none.
func TestCleanupCmd_BackupsFlagHelpNamesNoValue(t *testing.T) {
	flag := newCleanupCmd().Flags().Lookup("backups")
	if flag == nil {
		t.Fatal("cleanup has no --backups flag")
	}
	if name, _ := pflag.UnquoteUsage(flag); name != "" {
		t.Errorf("--backups help shows a value named %q, want none", name)
	}
}

// backedUpRuleB syncs rule b, edits its output by hand and syncs with
// --backup, so .claude/rules/b.md.bak is a recorded backup. It returns
// the spec path and the backup path.
func backedUpRuleB(t *testing.T) (specPath, bak string) {
	t.Helper()
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	specPath = filepath.Join(dir, ".agnostic-ai", "rules", "b.md")
	out := filepath.Join(dir, ".claude", "rules", "b.md")
	writeFile(t, specPath, "---\ndescription: b\n---\nRule B.\n")
	if err := runSync(t); err != nil {
		t.Fatal(err)
	}
	writeFile(t, out, "a hand edit\n")
	writeFile(t, specPath, "---\ndescription: b\n---\nRule B2.\n")
	if err := runSync(t, "--backup"); err != nil {
		t.Fatal(err)
	}
	return specPath, out + ".bak"
}

func TestCleanup_RemovesBackupOfDeletedSpecBeforeTheNextSync(t *testing.T) {
	specPath, bak := backedUpRuleB(t)
	if err := os.Remove(specPath); err != nil {
		t.Fatal(err)
	}

	if err := runCleanupBackups(".", false); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(bak); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("cleanup kept the backup of an output no spec generates: %v", err)
	}
}

func TestCleanup_KeepsABackupListedUnderUnmanaged(t *testing.T) {
	specPath, bak := backedUpRuleB(t)
	if err := os.Remove(specPath); err != nil {
		t.Fatal(err)
	}
	if err := runSync(t); err != nil {
		t.Fatal(err)
	}
	cfgPath := "agnostic-ai.yaml"
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, cfgPath, string(data)+"\nsync:\n  unmanaged:\n    - .claude/rules/b.md.bak\n")

	if err := runCleanupBackups(".", false); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(bak); err != nil {
		t.Errorf("cleanup removed a backup listed under sync.unmanaged: %v", err)
	}
}

func runCleanupBackups(root string, dryRun bool, outputs ...runOutput) error {
	return runCleanupBackupsWithRequirements(root, dryRun, requirementOptions{}, selectOutput(outputs))
}
