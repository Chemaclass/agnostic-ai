package projectfs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func linkProject(t *testing.T) (project, outside string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	return t.TempDir(), t.TempDir()
}

func TestCheckBookkeepingPath_AllowsALinkedSpecFolderOnlyWhenItHoldsSpecs(t *testing.T) {
	project, outside := linkProject(t)
	shared := filepath.Join(outside, "shared-specs")
	if err := os.MkdirAll(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, shared, filepath.Join(project, ".agnostic-ai"))
	ledger := filepath.Join(project, ".agnostic-ai", ".sync-state")

	if err := CheckBookkeepingPath(project, ledger); err == nil {
		t.Error("the ledger in a linked folder that holds no specs must be refused")
	}
	if err := os.WriteFile(filepath.Join(shared, "AGNOSTIC_AI.md"), []byte("Be brief.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckBookkeepingPath(project, ledger); err != nil {
		t.Errorf("the ledger in a linked spec folder must stay writable: %v", err)
	}
	if err := CheckProjectLinks(project, filepath.Join(project, ".agnostic-ai", "rules", "r1.md"), "write", false); err == nil {
		t.Error("an output written through the linked spec folder must be refused")
	}
	testutil.SymlinkOrSkip(t, ".agnostic-ai", filepath.Join(project, ".claude"))
	if err := CheckProjectLinks(project, filepath.Join(project, ".claude", "settings.json"), "write", false); err == nil {
		t.Error("an output folder linked into the linked spec folder must be refused")
	}
	testutil.SymlinkOrSkip(t, filepath.Join(outside, "profile"), filepath.Join(shared, ".sync-state"))
	err := CheckBookkeepingPath(project, ledger)
	if err == nil || !strings.Contains(err.Error(), "is a link to "+filepath.Join(outside, "profile")) {
		t.Errorf("a ledger linked elsewhere must be refused, got %v", err)
	}
}

// irregularInfo reports a link as Go reports a Windows junction since Go
// 1.23: ModeIrregular, not ModeSymlink.
type irregularInfo struct{ os.FileInfo }

func (i irregularInfo) Mode() os.FileMode {
	return i.FileInfo.Mode()&^os.ModeSymlink | os.ModeIrregular
}

func TestCheckProjectLinks_RefusesAJunctionOutsideTheProject(t *testing.T) {
	project, outside := linkProject(t)
	project, _ = filepath.EvalSymlinks(project)
	junction := filepath.Join(project, ".claude")
	if err := os.Symlink(outside, junction); err != nil {
		t.Fatal(err)
	}
	prior := lstat
	t.Cleanup(func() { lstat = prior })
	lstat = func(name string) (os.FileInfo, error) {
		info, err := prior(name)
		if err == nil && name == junction {
			return irregularInfo{info}, nil
		}
		return info, err
	}

	err := CheckProjectLinks(project, filepath.Join(junction, "x.md"), "write", false)
	if err == nil || !strings.Contains(err.Error(), "outside the project") {
		t.Fatalf("want a refusal through the junction, got %v", err)
	}
}

func TestCheckProjectLinks_AnIrregularFileThatIsNoLinkStaysPlain(t *testing.T) {
	project, _ := linkProject(t)
	project, _ = filepath.EvalSymlinks(project)
	placeholder := filepath.Join(project, "cloud.md")
	if err := os.WriteFile(placeholder, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	prior := lstat
	t.Cleanup(func() { lstat = prior })
	lstat = func(name string) (os.FileInfo, error) {
		info, err := prior(name)
		if err == nil && name == placeholder {
			return irregularInfo{info}, nil
		}
		return info, err
	}

	if err := CheckProjectLinks(project, placeholder, "write", false); err != nil {
		t.Fatalf("an irregular file that is no link was refused: %v", err)
	}
}

// DirectoryAlias makes a junction on Windows and a link elsewhere, so
// Windows runs check a real junction.
func TestCheckProjectLinks_DirectoryAliasOutsideIsRefusedAndInsideAllowed(t *testing.T) {
	project, outside := t.TempDir(), t.TempDir()
	testutil.DirectoryAlias(t, outside, filepath.Join(project, "out"))
	if err := os.Mkdir(filepath.Join(project, "shared"), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.DirectoryAlias(t, filepath.Join(project, "shared"), filepath.Join(project, "in"))

	if err := CheckProjectLinks(project, filepath.Join(project, "out", "x.md"), "write", false); err == nil {
		t.Error("a write through an alias leading outside the project was allowed")
	}
	if err := CheckProjectLinks(project, filepath.Join(project, "in", "x.md"), "write", false); err != nil {
		t.Errorf("a write through an alias inside the project was refused: %v", err)
	}
}

func TestCheckProjectLinks_AnIrregularEntryWithUnreadableLinkDataIsRefused(t *testing.T) {
	project, _ := linkProject(t)
	project, _ = filepath.EvalSymlinks(project)
	entry := filepath.Join(project, ".claude")
	if err := os.Mkdir(entry, 0o755); err != nil {
		t.Fatal(err)
	}
	priorLstat, priorReadlink := lstat, readlink
	t.Cleanup(func() { lstat, readlink = priorLstat, priorReadlink })
	lstat = func(name string) (os.FileInfo, error) {
		info, err := priorLstat(name)
		if err == nil && name == entry {
			return irregularInfo{info}, nil
		}
		return info, err
	}

	for _, tc := range []struct {
		err     error
		refused bool
	}{
		{syscall.ENOENT, false},
		{syscall.EINVAL, false},
		{syscall.EACCES, true},
		{errors.New("reparse data unreadable"), true},
	} {
		readlink = func(string) (string, error) { return "", &os.PathError{Op: "readlink", Path: entry, Err: tc.err} }
		err := CheckProjectLinks(project, filepath.Join(entry, "x.md"), "write", false)
		var refusal *LinkRefusal
		if got := errors.As(err, &refusal); got != tc.refused {
			t.Errorf("readlink error %v: refused %v, got %v", tc.err, got, err)
		}
	}
}

func TestIsLink_CountsAJunctionAndFailsClosedOnUnreadableData(t *testing.T) {
	project, outside := linkProject(t)
	project, _ = filepath.EvalSymlinks(project)
	junction := filepath.Join(project, "junction")
	if err := os.Symlink(outside, junction); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(project, "plain")
	if err := os.Mkdir(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	priorLstat, priorReadlink := lstat, readlink
	t.Cleanup(func() { lstat, readlink = priorLstat, priorReadlink })
	lstat = func(name string) (os.FileInfo, error) {
		info, err := priorLstat(name)
		if err == nil && (name == junction || name == plain) {
			return irregularInfo{info}, nil
		}
		return info, err
	}
	if !IsLink(junction) {
		t.Error("a junction is not reported as a link")
	}
	readlink = func(string) (string, error) { return "", syscall.EINVAL }
	if IsLink(plain) {
		t.Error("an irregular entry that is no link was reported as one")
	}
	readlink = func(string) (string, error) { return "", syscall.EACCES }
	if !IsLink(plain) {
		t.Error("an entry with unreadable link data was not treated as a link")
	}
}

func TestCheckLinkedRead_RefusesALinkOutsideEveryRoot(t *testing.T) {
	project, outside := linkProject(t)
	shared := t.TempDir()
	for path, body := range map[string]string{
		filepath.Join(outside, "creds"):        "secret",
		filepath.Join(project, "docs", "x.md"): "inside",
		filepath.Join(shared, "y.md"):          "shared",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(project, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".git", "config"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	rules := filepath.Join(project, "rules")
	if err := os.Mkdir(rules, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, filepath.Join(outside, "creds"), filepath.Join(rules, "abs.md"))
	testutil.SymlinkOrSkip(t, filepath.Join("..", "..", filepath.Base(outside), "creds"), filepath.Join(rules, "rel.md"))
	testutil.SymlinkOrSkip(t, filepath.Join("..", "docs", "x.md"), filepath.Join(rules, "in.md"))
	testutil.SymlinkOrSkip(t, filepath.Join("..", ".git", "config"), filepath.Join(rules, "git.md"))
	testutil.SymlinkOrSkip(t, filepath.Join(shared, "y.md"), filepath.Join(rules, "shared.md"))

	for _, name := range []string{"abs.md", "rel.md", "git.md"} {
		err := CheckLinkedRead(filepath.Join(rules, name), project)
		if _, ok := errors.AsType[*LinkRefusal](err); !ok || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: want a refusal naming the link, got %v", name, err)
		}
	}
	if err := CheckLinkedRead(filepath.Join(rules, "in.md"), project); err != nil {
		t.Errorf("a link inside the project was refused: %v", err)
	}
	if err := CheckLinkedRead(filepath.Join(rules, "shared.md"), project, shared); err != nil {
		t.Errorf("a link into another allowed root was refused: %v", err)
	}
}

func TestReadLinkedFile_ReadsAFileInsideARootAndRefusesALinkOutOfIt(t *testing.T) {
	project, outside := linkProject(t)
	for path, body := range map[string]string{
		filepath.Join(outside, "creds"):          "secret",
		filepath.Join(project, "notes.md"):       "plain",
		filepath.Join(project, "docs", "x.md"):   "inside",
		filepath.Join(outside, "dir", "in.md"):   "through a folder",
		filepath.Join(project, ".git", "config"): "git",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	testutil.SymlinkOrSkip(t, filepath.Join("docs", "x.md"), filepath.Join(project, "in.md"))
	testutil.SymlinkOrSkip(t, filepath.Join(outside, "creds"), filepath.Join(project, "out.md"))
	testutil.SymlinkOrSkip(t, filepath.Join(outside, "dir"), filepath.Join(project, "dir"))
	testutil.SymlinkOrSkip(t, filepath.Join(".git", "config"), filepath.Join(project, "git.md"))
	testutil.SymlinkOrSkip(t, "loop.md", filepath.Join(project, "loop.md"))
	testutil.SymlinkOrSkip(t, filepath.Join(outside, "not-there"), filepath.Join(project, "dangling.md"))

	for name, want := range map[string]string{"notes.md": "plain", "in.md": "inside"} {
		if got, err := ReadLinkedFile(filepath.Join(project, name), project); err != nil || string(got) != want {
			t.Errorf("%s: got %q, %v, want %q", name, got, err, want)
		}
	}
	for _, name := range []string{"out.md", filepath.Join("dir", "in.md"), "git.md", "loop.md", "dangling.md"} {
		got, err := ReadLinkedFile(filepath.Join(project, name), project)
		if _, ok := errors.AsType[*LinkRefusal](err); !ok || !strings.Contains(err.Error(), name) || len(got) != 0 {
			t.Errorf("%s: want a refusal naming the path and no data, got %q, %v", name, got, err)
		}
	}
	if got, err := ReadLinkedFile(filepath.Join(project, "dir", "in.md"), project, filepath.Join(project, "dir")); err != nil || string(got) != "through a folder" {
		t.Errorf("a file in a linked folder that is itself a root: got %q, %v", got, err)
	}
	testutil.SymlinkOrSkip(t, "not-there.md", filepath.Join(project, "dangling-inside.md"))
	for _, name := range []string{"missing.md", "dangling-inside.md"} {
		if _, err := ReadLinkedFile(filepath.Join(project, name), project); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: want fs.ErrNotExist, got %v", name, err)
		}
	}
	if _, err := ReadLinkedFile(filepath.Join(project, "docs"), project); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a folder: want an error other than fs.ErrNotExist, got %v", err)
	}
}

// A link that leads outside when the file is opened and inside when the
// checks follow it must not hand over the outside file.
func TestReadLinkedFile_RefusesALinkSwappedBetweenTheChecksAndTheOpen(t *testing.T) {
	project, outside := linkProject(t)
	for path, body := range map[string]string{
		filepath.Join(outside, "creds"):    "secret",
		filepath.Join(project, "notes.md"): "inside",
	} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(project, "AGNOSTIC_AI.md")
	testutil.SymlinkOrSkip(t, "notes.md", link)
	relink := func(target string) {
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	prior := readlink
	t.Cleanup(func() { readlink = prior })
	// Both checks read a link that stays inside the project. In between,
	// when the file is opened, it leads outside.
	reads := 0
	readlink = func(name string) (string, error) {
		if filepath.Base(name) != filepath.Base(link) {
			return prior(name)
		}
		reads++
		if reads == 2 {
			relink("notes.md")
		}
		target, err := prior(name)
		if reads == 1 {
			relink(filepath.Join(outside, "creds"))
		}
		return target, err
	}

	got, err := ReadLinkedFile(link, project)
	if _, ok := errors.AsType[*LinkRefusal](err); !ok || len(got) != 0 || reads != 2 {
		t.Errorf("want a refusal and no data after 2 checks, got %q, %v after %d", got, err, reads)
	}
}

// A Windows junction links a folder, and reports as irregular, not as a
// link: a file read through one is checked where the junction leads.
func TestReadLinkedFile_RefusesAFileBelowAJunctionOutOfTheRoots(t *testing.T) {
	project, outside := linkProject(t)
	project, _ = filepath.EvalSymlinks(project)
	if err := os.WriteFile(filepath.Join(outside, "AGNOSTIC_AI.md"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	junction := filepath.Join(project, "local")
	testutil.SymlinkOrSkip(t, outside, junction)
	prior := lstat
	t.Cleanup(func() { lstat = prior })
	lstat = func(name string) (os.FileInfo, error) {
		info, err := prior(name)
		if err == nil && name == junction {
			return irregularInfo{info}, nil
		}
		return info, err
	}

	got, err := ReadLinkedFile(filepath.Join(junction, "AGNOSTIC_AI.md"), project)
	if _, ok := errors.AsType[*LinkRefusal](err); !ok || len(got) != 0 {
		t.Errorf("want a refusal and no data, got %q, %v", got, err)
	}
	if got, err := ReadLinkedFile(filepath.Join(junction, "AGNOSTIC_AI.md"), project, junction); err != nil || string(got) != "secret" {
		t.Errorf("a junction that is itself a root: got %q, %v", got, err)
	}
}
