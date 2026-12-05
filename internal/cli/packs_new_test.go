package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestPacksNew_ThenCheckPassesWithoutAProject(t *testing.T) {
	dir := testutil.TempCwd(t)
	out, err := runCLI(t, "packs", "new", "demo")
	if err != nil {
		t.Fatalf("packs new: %v\n%s", err, out)
	}
	for _, path := range []string{"skills/demo/SKILL.md", "mcps/demo.yaml", "README.md"} {
		if _, err := os.Stat(filepath.Join(dir, "demo", filepath.FromSlash(path))); err != nil {
			t.Errorf("packs new left out %s: %v", path, err)
		}
	}
	if !strings.Contains(readFile(t, "demo/mcps/demo.yaml"), "command-candidates:") {
		t.Error("the scaffolded server does not use command-candidates")
	}
	if out, err := runCLI(t, "packs", "check", "demo"); err != nil {
		t.Fatalf("packs check of a new pack: %v\n%s", err, out)
	}
	mustNotExist(t, "agnostic-ai.yaml", ".agnostic-ai")
}

func TestPacksNew_RefusesANonEmptyFolderAndLeavesItUntouched(t *testing.T) {
	testutil.TempCwd(t)
	writeFile(t, "demo/notes.txt", "mine\n")
	writeFile(t, "demo/README.md", "my readme\n")
	before := snapshotFiles(t, "demo/notes.txt", "demo/README.md")
	out, err := runCLI(t, "packs", "new", "demo")
	if err == nil {
		t.Fatalf("packs new into a non-empty folder succeeded\n%s", out)
	}
	for path, content := range before {
		if got := readFile(t, path); got != content {
			t.Errorf("%s changed to %q", path, got)
		}
	}
	mustNotExist(t, "demo/skills", "demo/mcps")
	entries, _ := os.ReadDir("demo")
	if len(entries) != 2 {
		t.Errorf("demo holds %d entries, want the 2 it started with", len(entries))
	}
}

func TestPacksNew_UsesAnEmptyFolderAndRefusesAFileOrALink(t *testing.T) {
	dir := testutil.TempCwd(t)
	if err := os.Mkdir("empty", 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := runCLI(t, "packs", "new", "empty"); err != nil {
		t.Fatalf("packs new into an empty folder: %v\n%s", err, out)
	}
	writeFile(t, "plain", "a file\n")
	if _, err := runCLI(t, "packs", "new", "plain"); err == nil {
		t.Error("packs new over a file succeeded")
	}
	if got := readFile(t, "plain"); got != "a file\n" {
		t.Errorf("the file changed to %q", got)
	}
	outside := filepath.Join(dir, "outside")
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, "linked"); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := runCLI(t, "packs", "new", "linked"); err == nil {
		t.Error("packs new through a link succeeded")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("packs new wrote %d entries through the link", len(entries))
	}
}

func TestPacksNew_NameMustBeASpecName(t *testing.T) {
	testutil.TempCwd(t)
	for _, args := range [][]string{
		{"packs", "new", "My_Pack"},
		{"packs", "new", "pack", "--name", "../escape"},
		{"packs", "new", "pack", "--name", "a/b"},
		{"packs", "new", "pack", "--name", "Upper"},
	} {
		if out, err := runCLI(t, args...); err == nil {
			t.Errorf("%v succeeded\n%s", args, out)
		}
	}
	mustNotExist(t, "My_Pack", "pack", "escape", "../escape")
	if out, err := runCLI(t, "packs", "new", "My_Pack", "--name", "acme"); err != nil {
		t.Fatalf("packs new --name: %v\n%s", err, out)
	}
	mustNotExist(t, "My_Pack/mcps/My_Pack.yaml")
	if _, err := os.Stat("My_Pack/mcps/acme.yaml"); err != nil {
		t.Error(err)
	}
}

func TestPacksNew_DoesNotWriteOutsideTheFolder(t *testing.T) {
	dir := testutil.TempCwd(t)
	nested := filepath.Join("a", "b", "pack")
	if out, err := runCLI(t, "packs", "new", nested); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var found []string
	_ = filepath.WalkDir(dir, func(path string, _ os.DirEntry, _ error) error {
		rel, _ := filepath.Rel(dir, path)
		if rel != "." && !strings.HasPrefix(rel, "a") {
			found = append(found, rel)
		}
		return nil
	})
	if len(found) != 0 {
		t.Errorf("packs new wrote outside the folder: %v", found)
	}
}

func TestPacksNew_PackInstallsWithPacksAddInAProject(t *testing.T) {
	dir := testutil.TempCwd(t)
	pack := filepath.Join(dir, "made", "demo")
	if out, err := runCLI(t, "packs", "new", pack); err != nil {
		t.Fatalf("packs new: %v\n%s", err, out)
	}
	project := filepath.Join(dir, "project")
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cursor]\n")
	testutil.Chdir(t, project)
	if out, err := runCLI(t, "packs", "add", "../made/demo"); err != nil {
		t.Fatalf("packs add: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	for _, path := range []string{".claude/skills/demo/SKILL.md", ".mcp.json", ".cursor/mcp.json"} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("sync did not write %s: %v", path, err)
		}
	}
}

func TestPacksNew_TrailingSlashDoesNotFollowALink(t *testing.T) {
	dir := testutil.TempCwd(t)
	outside := filepath.Join(dir, "outside")
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, "lnk"); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if out, err := runCLI(t, "packs", "new", "lnk/", "--name", "z"); err == nil {
		t.Errorf("packs new through a link with a trailing slash succeeded\n%s", out)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("packs new wrote %d entries through the link", len(entries))
	}
}

func TestPacksNew_HintsAreSafeAndInstallable(t *testing.T) {
	testutil.TempCwd(t)
	out, err := runCLI(t, "packs", "new", "her dir", "--name", "acme")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, "packs add './her dir'") {
		t.Errorf("the install hint is not a local folder source\n%s", out)
	}
	out, err = runCLI(t, "packs", "new", "q\x1b[2J/acme")
	if err != nil {
		t.Skipf("the platform refuses the folder name: %v", err)
	}
	if strings.ContainsAny(out, "\x1b\x07") {
		t.Errorf("output holds a control character: %q", out)
	}
}

func TestPacksNew_RefusesAFolderPacksCheckCouldNotRead(t *testing.T) {
	testutil.TempCwd(t)
	if out, err := runCLI(t, "packs", "new", ".hidden", "--name", "acme"); err == nil {
		t.Errorf("packs new made a folder whose name packs check refuses\n%s", out)
	}
	mustNotExist(t, ".hidden")
}
