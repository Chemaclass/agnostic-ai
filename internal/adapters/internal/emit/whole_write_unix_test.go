//go:build unix

package emit

import (
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const partialWriteDir = "AGNOSTIC_AI_PARTIAL_WRITE_DIR"

// TestPartialWriteHelperProcess runs a transaction under a file size
// limit below the new length of grown.md, then rolls it back.
func TestPartialWriteHelperProcess(t *testing.T) {
	dir := os.Getenv(partialWriteDir)
	if dir == "" {
		t.Skip("helper process")
	}
	limitFileSize(t, 128)
	sess := NewSession(NewNotes(io.Discard))
	sess.StartTransaction()
	sess.StartDetailedRecording()
	if err := sess.WriteFile(filepath.Join(dir, "other.md"), "new other", false); err != nil {
		t.Fatalf("small write: %v", err)
	}
	if err := sess.WriteFile(filepath.Join(dir, "grown.md"), strings.Repeat("n", 256), false); err == nil {
		t.Fatal("a write past the file size limit succeeded")
	}
	if err := sess.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
}

func TestWriteFile_KeepsAnOutputWhoseWriteFailsPartway(t *testing.T) {
	dir := t.TempDir()
	old := strings.Repeat("o", 100) + "\n"
	writeModeFile(t, filepath.Join(dir, "grown.md"), old, 0o644)
	writeModeFile(t, filepath.Join(dir, "other.md"), "old other\n", 0o644)
	writeModeFile(t, filepath.Join(dir, "untouched.md"), "untouched\n", 0o644)

	cmd := exec.Command(os.Args[0], "-test.run=^TestPartialWriteHelperProcess$", "-test.v")
	cmd.Env = append(os.Environ(), partialWriteDir+"="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("helper: %v\n%s", err, out)
	}

	for name, want := range map[string]string{"grown.md": old, "other.md": "old other\n", "untouched.md": "untouched\n"} {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != want {
			t.Errorf("%s = %q (%v), want %q", name, got, err, want)
		}
	}
	if names := entryNames(t, dir); len(names) != 3 {
		t.Errorf("folder holds %v, want only the three outputs", names)
	}
}

func TestWriteFile_RefusesAnOutputWithAnotherHardLink(t *testing.T) {
	dir := t.TempDir()
	path, other := filepath.Join(dir, "CLAUDE.md"), filepath.Join(dir, "notes.md")
	writeModeFile(t, path, "old\n", 0o644)
	if err := os.Link(path, other); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	before := statOf(t, path)
	sess := NewSession(NewNotes(io.Discard))
	sess.StartTransaction()
	sess.StartDetailedRecording()

	err := sess.WriteFile(path, "new\n", false)

	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "hard link") {
		t.Fatalf("err = %v, want a refusal naming %s and its hard link", err, path)
	}
	for _, p := range []string{path, other} {
		if got, _ := os.ReadFile(p); string(got) != "old\n" {
			t.Errorf("%s = %q, want the old bytes", p, got)
		}
		if !os.SameFile(before, statOf(t, p)) {
			t.Errorf("%s moved to another inode", p)
		}
	}
	if err := sess.Rollback(); err != nil {
		t.Errorf("rollback: %v", err)
	}
}

func TestWriteFile_LeavesAnUnchangedHardLinkedOutputAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "CLAUDE.md")
	writeModeFile(t, path, "same\n", 0o644)
	if err := os.Link(path, filepath.Join(dir, "notes.md")); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	sess := NewSession(NewNotes(io.Discard))
	sess.StartDetailedRecording()

	if err := sess.WriteFile(path, "same\n", false); err != nil {
		t.Fatalf("an unchanged hard-linked output needs no write: %v", err)
	}
}

func TestPreviewSharedOutput_KeepsAnEditedTargetBeforeCheckingItsLink(t *testing.T) {
	project, outside := linkProject(t)
	const path = "CLAUDE.md"
	native := filepath.Join(outside, "fixture.md")
	writeModeFile(t, native, "hand edit\n", 0o644)
	if err := os.Link(native, filepath.Join(outside, "peer.md")); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	testutil.SymlinkOrSkip(t, native, path)
	file := CapturedFile{Path: path, Content: "new render\n"}

	sess := NewSession(NewNotes(io.Discard))
	sess.SetProjectRoot(project)
	err := sess.PreviewSharedOutput(file)
	wantLinkRefusal(t, err, path, "outside the project")

	sess.KeepEditsSince(map[string]string{path: ContentSum("earlier render\n")})
	if err := sess.PreviewSharedOutput(file); err != nil {
		t.Errorf("keeping the edited output preview returned %v", err)
	}
}

func TestWriteFile_KeepsAHandEditWhoseBackupIsAHardLinkToIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "SKILL.md")
	writeModeFile(t, path, "hand edit\n", 0o644)
	if err := os.Link(path, path+".bak"); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	sess := NewSession(NewNotes(io.Discard))
	sess.BackUpEditsSince(map[string]string{path: ContentSum("generated\n")})
	sess.StartTransaction()

	if err := sess.WriteFile(path, "generated twice\n", false); err != nil {
		t.Fatalf("a hand edit kept by its backup must not stop sync: %v", err)
	}
	if got := sess.BackupBlockedEdits(); len(got) != 1 || got[0] != path {
		t.Errorf("kept edits = %v, want %s", got, path)
	}
	if got, _ := os.ReadFile(path); string(got) != "hand edit\n" {
		t.Errorf("content = %q, want the hand edit", got)
	}
}

func TestRollback_RemovesTheBackupOfARefusedHardLinkedEdit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "SKILL.md")
	writeModeFile(t, path, "hand edit\n", 0o644)
	if err := os.Link(path, filepath.Join(dir, "notes.md")); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	sess := NewSession(NewNotes(io.Discard))
	sess.BackUpEditsSince(map[string]string{path: ContentSum("generated\n")})
	sess.StartTransaction()

	if err := sess.WriteFile(path, "generated twice\n", false); err == nil || !strings.Contains(err.Error(), "hard link") {
		t.Fatalf("err = %v, want the hard-link refusal", err)
	}
	if err := sess.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	if _, err := os.Lstat(path + ".bak"); !os.IsNotExist(err) {
		t.Errorf("the refused run left its backup: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "hand edit\n" {
		t.Errorf("content = %q, want the hand edit", got)
	}
}

func TestWriteFile_RewritesAFileItCreatedThisRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "CLAUDE.md")
	sess := NewSession(NewNotes(io.Discard))
	sess.StartTransaction()
	sess.StartDetailedRecording()

	if err := sess.WriteFile(path, "first\n", false); err != nil {
		t.Fatal(err)
	}
	if err := sess.WriteFile(path, "second\n", false); err != nil {
		t.Fatalf("rewrite of the run's own new file: %v", err)
	}
}

func TestWriteFile_RefusesAnOutputWithoutOwnerWrite(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes any file")
	}
	path := filepath.Join(t.TempDir(), "CLAUDE.md")
	writeModeFile(t, path, "old\n", 0o444)

	err := NewSession(NewNotes(io.Discard)).WriteFile(path, "new\n", false)

	if err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("err = %v, want a refusal naming %s", err, path)
	}
	if got, _ := os.ReadFile(path); string(got) != "old\n" {
		t.Errorf("content = %q, want the old bytes", got)
	}
	if mode := statOf(t, path).Mode().Perm(); mode != 0o444 {
		t.Errorf("mode = %v, want 0444", mode)
	}
}

func TestSharedOutput_NamesAnotherUsersFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root gives the owner back instead")
	}
	info := fakeInfo{sys: &syscall.Stat_t{Nlink: 1, Uid: uint32(os.Geteuid() + 1)}}
	if got := sharedOutput(info); got != foreignOwner {
		t.Errorf("sharedOutput = %q, want %q", got, foreignOwner)
	}
	info.sys = &syscall.Stat_t{Nlink: 1, Uid: uint32(os.Geteuid())}
	if got := sharedOutput(info); got != "" {
		t.Errorf("sharedOutput of the user's own file = %q, want none", got)
	}
}

func TestWriteFile_PreservesSharedGroupOnReplaceAndRollback(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("group preservation must work without root")
	}
	groups, err := os.Getgroups()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "CLAUDE.md")
	writeModeFile(t, path, "before\n", 0o660)
	inherited := statOf(t, path).Sys().(*syscall.Stat_t)
	group := -1
	for _, gid := range groups {
		if gid != os.Getegid() && gid != int(inherited.Gid) {
			group = gid
			break
		}
	}
	if group < 0 {
		t.Skip("needs a supplementary group that a new file does not inherit")
	}
	if err := os.Chown(path, -1, group); err != nil {
		t.Skipf("cannot set a test file to the supplementary group: %v", err)
	}
	before := statOf(t, path)
	session := NewSession(NewNotes(io.Discard))
	session.StartTransaction()
	session.StartDetailedRecording()
	if err := session.WriteFile(path, "after\n", false); err != nil {
		t.Fatal(err)
	}
	if os.SameFile(before, statOf(t, path)) {
		t.Error("updated output was not replaced")
	}
	check := func(content string) {
		t.Helper()
		if got, err := os.ReadFile(path); err != nil || string(got) != content {
			t.Errorf("content = %q (%v), want %q", got, err, content)
		}
		info := statOf(t, path)
		owner := info.Sys().(*syscall.Stat_t)
		if int(owner.Uid) != os.Geteuid() || int(owner.Gid) != group || info.Mode().Perm() != 0o660 {
			t.Errorf("owner:group/mode = %d:%d/%o, want %d:%d/660", owner.Uid, owner.Gid, info.Mode().Perm(), os.Geteuid(), group)
		}
	}
	check("after\n")
	if err := session.Rollback(); err != nil {
		t.Fatal(err)
	}
	check("before\n")
}

func TestWriteFile_UpdatesTheTargetOfAnInProjectLink(t *testing.T) {
	project, _ := linkProject(t)
	writeModeFile(t, filepath.Join(project, "AGENTS.md"), "old\n", 0o640)
	testutil.SymlinkOrSkip(t, "AGENTS.md", "CLAUDE.md")

	if err := NewSession(NewNotes(io.Discard)).WriteFile("CLAUDE.md", "new\n", false); err != nil {
		t.Fatal(err)
	}

	if info, err := os.Lstat("CLAUDE.md"); err != nil || info.Mode()&fs.ModeSymlink == 0 {
		t.Fatalf("CLAUDE.md is no longer a link: %v", err)
	}
	if got, _ := os.ReadFile("AGENTS.md"); string(got) != "new\n" {
		t.Errorf("AGENTS.md = %q, want the new bytes", got)
	}
	if mode := statOf(t, "AGENTS.md").Mode().Perm(); mode != 0o640 {
		t.Errorf("AGENTS.md mode = %v, want 0640", mode)
	}
	if names := entryNames(t, project); len(names) != 2 {
		t.Errorf("project holds %v, want only the link and its target", names)
	}
}

func writeModeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func statOf(t *testing.T, path string) fs.FileInfo {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

type fakeInfo struct{ sys any }

func (fakeInfo) Name() string       { return "CLAUDE.md" }
func (fakeInfo) Size() int64        { return 0 }
func (fakeInfo) Mode() fs.FileMode  { return 0o644 }
func (fakeInfo) ModTime() time.Time { return time.Time{} }
func (fakeInfo) IsDir() bool        { return false }
func (f fakeInfo) Sys() any         { return f.sys }

// limitFileSize caps the size of files this process writes until the test
// ends, so the coverage data written at exit still fits.
func limitFileSize(t *testing.T, n uint64) {
	t.Helper()
	var prev syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &prev); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: n, Max: prev.Max}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &prev); err != nil {
			t.Error(err)
		}
	})
}
