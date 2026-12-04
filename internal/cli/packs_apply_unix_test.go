//go:build unix

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestPacksApply_PreservesNativeMCPGroup(t *testing.T) {
	makePackApplyFixture(t, false)
	const path = ".mcp.json"
	_, group := writePackApplyGroupFixture(t, path)

	runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude")
	wantPackApplyLaunch(t, path, "mcpServers", packApplyFixtureMCP, "fixture-program", "show")
	wantPackApplyFileGroup(t, path, group)

	runPackApplyFixture(t, packApplyFixtureName, "--remove")
	wantPackApplyFileGroup(t, path, group)
	if got := readFile(t, path); got != packApplyOtherServer {
		t.Errorf("native file after removal = %q, want %q", got, packApplyOtherServer)
	}
}

func TestPacksApply_RollbackRestoresRemovedNativeMCPGroup(t *testing.T) {
	dir := t.TempDir()
	const rel = ".mcp.json"
	path := filepath.Join(dir, rel)
	_, group := writePackApplyGroupFixture(t, path)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	plan := packApplyPlan{root: root, name: packApplyFixtureName, files: map[string]*builtinFileChange{}}
	file, err := plan.file(rel)
	if err != nil {
		t.Fatal(err)
	}
	file.remove = true
	changes, err := plan.changes()
	if err != nil {
		t.Fatal(err)
	}
	const refused = "later.json"
	writeFile(t, filepath.Join(dir, refused), packApplyOtherServer)
	before, err := snapshotBuiltinFile(root, refused)
	if err != nil {
		t.Fatal(err)
	}
	groupErr := errors.New("fixture cannot restore the later file's group")
	changes = append(changes, builtinFileChange{
		Path: refused, before: before, remove: true,
		prepare: func(*os.File) error { return groupErr },
	})
	journal, err := applyBuiltinFilesAt(dir, root, changes, nil)
	if !errors.Is(err, groupErr) || len(journal.writes) != 1 {
		t.Fatalf("apply = %v after %d writes, want the later refusal after one deletion", err, len(journal.writes))
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stat after removal = %v, want absence", err)
	}
	if _, err := journal.rollback(dir); err != nil {
		t.Fatal(err)
	}
	wantPackApplyFileGroup(t, path, group)
	if got := readFile(t, path); got != packApplyOtherServer {
		t.Errorf("native file after rollback = %q, want %q", got, packApplyOtherServer)
	}
}

func TestPacksApply_RefusesRemovalWithoutRestorableGroup(t *testing.T) {
	dir := t.TempDir()
	const rel = ".mcp.json"
	path := filepath.Join(dir, rel)
	writeFile(t, path, packApplyOtherServer)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	before, err := snapshotBuiltinFile(root, rel)
	if err != nil {
		t.Fatal(err)
	}
	groupErr := errors.New("fixture cannot restore the file group")
	change := builtinFileChange{
		Path: rel, before: before, remove: true,
		prepare: func(pending *os.File) error {
			info, err := pending.Stat()
			if err != nil || info.Size() != 0 || info.Mode().Perm()&0o077 != 0 || os.SameFile(info, before.info) {
				t.Errorf("group check must use a separate empty private file, got %v (%v)", info, err)
			}
			return groupErr
		},
	}
	journal, err := applyBuiltinFilesAt(dir, root, []builtinFileChange{change}, nil)
	if !errors.Is(err, groupErr) || len(journal.writes) != 0 {
		t.Fatalf("apply = %v after %d writes, want refusal before any write", err, len(journal.writes))
	}
	if err := checkBuiltinFile(root, rel, before); err != nil {
		t.Error(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Errorf("project files = %v (%v), want only the original file", entries, err)
	}
}

func TestPacksApply_RejectsConcurrentNativeMCPGroupChange(t *testing.T) {
	for _, tc := range []struct {
		name             string
		remove, rollback bool
	}{
		{name: "replace"},
		{name: "remove", remove: true},
		{name: "rollback", rollback: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			const rel = ".mcp.json"
			const updated = "{}\n"
			path := filepath.Join(dir, rel)
			inherited, _ := writePackApplyGroupFixture(t, path)
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = root.Close() })
			before, err := snapshotBuiltinFile(root, rel)
			if err != nil {
				t.Fatal(err)
			}
			change := builtinFileChange{
				Path: rel, before: before, after: []byte(updated), remove: tc.remove,
				prepare: preserveSettingsFileGroup(before.info),
			}
			want := before
			if tc.rollback {
				journal, runErr := applyBuiltinFilesAt(dir, root, []builtinFileChange{change}, nil)
				if runErr != nil {
					t.Fatal(runErr)
				}
				want = journal.writes[0].after
				if err := os.Chown(path, -1, inherited); err != nil {
					t.Fatal(err)
				}
				_, err = journal.rollback(dir)
			} else {
				_, err = applyBuiltinFilesAt(dir, root, []builtinFileChange{change}, func(path string) error {
					return root.Chown(path, -1, inherited)
				})
			}
			if err == nil || !strings.Contains(err.Error(), "changed since it was read") {
				t.Errorf("operation = %v, want refusal after the group changed", err)
			}
			wantPackApplyFileGroup(t, path, inherited)
			after, err := snapshotBuiltinFile(root, rel)
			if err != nil {
				t.Fatal(err)
			}
			if !os.SameFile(want.info, after.info) || !want.info.ModTime().Equal(after.info.ModTime()) || string(want.data) != string(after.data) {
				t.Error("operation changed more than the fixture's group update")
			}
		})
	}
}

func writePackApplyGroupFixture(t *testing.T, path string) (int, int) {
	t.Helper()
	if err := os.WriteFile(path, []byte(packApplyOtherServer), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	inherited := int(info.Sys().(*syscall.Stat_t).Gid)
	groups, err := os.Getgroups()
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range groups {
		if group != inherited && os.Chown(path, -1, group) == nil {
			return inherited, group
		}
	}
	t.Skip("needs a group that the process can set and a new file does not inherit")
	return 0, 0
}

func wantPackApplyFileGroup(t *testing.T, path string, group int) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	metadata := info.Sys().(*syscall.Stat_t)
	if int(metadata.Uid) != os.Geteuid() || int(metadata.Gid) != group || info.Mode().Perm() != 0o640 {
		t.Errorf("owner:group/mode = %d:%d/%o, want %d:%d/640", metadata.Uid, metadata.Gid, info.Mode().Perm(), os.Geteuid(), group)
	}
}
