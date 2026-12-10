package emit

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestRollback_LeavesOutputUntouchedWhenItsBackupFails(t *testing.T) {
	t.Parallel()
	const original = "original\n"
	for _, action := range []string{"write", "detailed write", "remove copy"} {
		t.Run(action, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "notes.md")
			testutil.WriteFile(t, path, original)
			stamp := time.Unix(1600000000, 0)
			if err := os.Chtimes(path, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(path+".bak", 0o755); err != nil {
				t.Fatal(err)
			}
			sess := NewSession(NewNotes(io.Discard))
			sess.SetBackup(true)
			sess.StartTransaction()
			if action == "detailed write" {
				sess.StartDetailedRecording()
			}
			var err error
			if action == "remove copy" {
				_, err = sess.RemoveCopy(path, ContentSum(original), false)
			} else {
				err = sess.WriteFile(path, "replacement", false)
			}
			if err == nil {
				t.Fatal("expected backup to fail")
			}
			if err := sess.Rollback(); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if !info.ModTime().Equal(stamp) {
				t.Errorf("rollback rewrote %s after its backup failed", path)
			}
		})
	}
}

func TestWriteFile_BackupCreatesBakWhenContentDiffers(t *testing.T) {
	t.Parallel()
	sess := NewSession(NewNotes(io.Discard))
	dir := t.TempDir()
	path := filepath.Join(dir, "CLAUDE.md")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	sess.SetBackup(true)
	defer sess.SetBackup(false)

	if err := sess.WriteFile(path, "new", false); err != nil {
		t.Fatal(err)
	}
	bak, err := os.ReadFile(path + ".bak")
	if err != nil {
		t.Fatal(err)
	}
	if string(bak) != "old" {
		t.Errorf("expected .bak to hold old content, got %q", bak)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new\n" {
		t.Errorf("expected new content (normalized newline), got %q", got)
	}
}

func TestWriteFile_BackupSkippedWhenContentEqual(t *testing.T) {
	t.Parallel()
	sess := NewSession(NewNotes(io.Discard))
	dir := t.TempDir()
	path := filepath.Join(dir, "CLAUDE.md")
	// File on disk already ends with normalized trailing newline so the
	// no-op compare path matches what WriteFile normalizes the input to.
	if err := os.WriteFile(path, []byte("same\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sess.SetBackup(true)
	defer sess.SetBackup(false)

	if err := sess.WriteFile(path, "same", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".bak"); !os.IsNotExist(err) {
		t.Errorf("expected no .bak when content matches, err=%v", err)
	}
}

func TestWriteFile_BackupSkippedForNewFile(t *testing.T) {
	t.Parallel()
	sess := NewSession(NewNotes(io.Discard))
	dir := t.TempDir()
	path := filepath.Join(dir, "fresh.md")
	sess.SetBackup(true)
	defer sess.SetBackup(false)

	if err := sess.WriteFile(path, "content", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".bak"); !os.IsNotExist(err) {
		t.Errorf("expected no .bak when no prior file, err=%v", err)
	}
}

func TestWriteFile_BackupOffByDefault(t *testing.T) {
	t.Parallel()
	sess := NewSession(NewNotes(io.Discard))
	dir := t.TempDir()
	path := filepath.Join(dir, "CLAUDE.md")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := sess.WriteFile(path, "new", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".bak"); !os.IsNotExist(err) {
		t.Errorf("expected no .bak with backup off, err=%v", err)
	}
}

func TestWriteFile_BackupKeepsTheSourceMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX permission bits")
	}
	t.Parallel()
	sess := NewSession(NewNotes(io.Discard))
	path := filepath.Join(t.TempDir(), ".mcp.json")
	if err := os.WriteFile(path, []byte(`{"token":"secret"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	sess.SetBackup(true)

	if err := sess.WriteFile(path, "{}", false); err != nil {
		t.Fatal(err)
	}
	assertMode(t, path+".bak", 0o600)
}

func TestRemoveCopy_BackupKeepsTheSourceMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX permission bits")
	}
	t.Parallel()
	sess := NewSession(NewNotes(io.Discard))
	path := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(path, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	sess.SetBackup(true)

	if _, err := sess.RemoveCopy(path, ContentSum("private"), false); err != nil {
		t.Fatal(err)
	}
	assertMode(t, path+".bak", 0o600)
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s mode = %o, want %o", filepath.Base(path), got, want)
	}
}

func TestWriteFile_BackupNarrowsAnEarlierWideBackup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX permission bits")
	}
	t.Parallel()
	sess := NewSession(NewNotes(io.Discard))
	path := filepath.Join(t.TempDir(), ".mcp.json")
	if err := os.WriteFile(path, []byte(`{"token":"secret"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".bak", []byte("older"), 0o644); err != nil {
		t.Fatal(err)
	}
	sess.SetBackup(true)

	if err := sess.WriteFile(path, "{}", false); err != nil {
		t.Fatal(err)
	}
	assertMode(t, path+".bak", 0o600)
}

func TestWriteFile_BackupRefusesALinkedBackup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	t.Parallel()
	sess := NewSession(NewNotes(io.Discard))
	dir := t.TempDir()
	path := filepath.Join(dir, "CLAUDE.md")
	outside := filepath.Join(dir, "outside.txt")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path+".bak"); err != nil {
		t.Fatal(err)
	}
	sess.BackUpEditsSince(map[string]string{path: ContentSum("old")})
	sess.SetBackup(true)

	if err := sess.WriteFile(path, "new", false); err == nil {
		t.Error("backup accepted a symlink")
	}
	if got, _ := os.ReadFile(path); string(got) != "old" {
		t.Errorf("output = %q, want it untouched", got)
	}
	if got, _ := os.ReadFile(outside); string(got) != "keep" {
		t.Errorf("link target = %q, want it untouched", got)
	}
}

func TestWriteFile_BackupKeepsAnEarlierBackupOverAnUnchangedOutput(t *testing.T) {
	t.Parallel()
	for _, detailed := range []bool{false, true} {
		dir := t.TempDir()
		path := filepath.Join(dir, "rule.md")
		testutil.WriteFile(t, path, "v2")
		testutil.WriteFile(t, path+".bak", "v1\nhand edit\n")
		sess := NewSession(NewNotes(io.Discard))
		sess.BackUpEditsSince(map[string]string{path: ContentSum("v2")})
		sess.SetBackup(true)
		if detailed {
			sess.StartDetailedRecording()
		}

		if err := sess.WriteFile(path, "v3", false); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path + ".bak"); string(got) != "v1\nhand edit\n" {
			t.Errorf("detailed=%v: .bak = %q, want the earlier hand edit kept", detailed, got)
		}
		if got, _ := os.ReadFile(path); string(got) != "v3\n" {
			t.Errorf("detailed=%v: output = %q, want %q", detailed, got, "v3\n")
		}
	}
}
