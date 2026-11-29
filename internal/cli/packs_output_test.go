package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestPacksAdd_SaysReinstalledForAnInstalledPack(t *testing.T) {
	root := testutil.TempCwd(t)
	src := filepath.Join(t.TempDir(), "team")
	writeFile(t, filepath.Join(src, "rules", "x.md"), "---\nname: x\n---\nbody")

	var out bytes.Buffer
	for range 2 {
		if err := runPacksAdd(root, src, "", &out); err != nil {
			t.Fatalf("add: %v", err)
		}
	}
	if got := out.String(); got != "✓ added team\n✓ reinstalled team\n" {
		t.Errorf("add twice printed %q", got)
	}

	out.Reset()
	if err := runPacksList(root, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "@") {
		t.Errorf("a local pack has no Git ref to show: %q", out.String())
	}
}

func TestPacksAdd_AMissingFolderNamesTheErrorOnce(t *testing.T) {
	root := testutil.TempCwd(t)
	err := runPacksAdd(root, "./nope", "", &bytes.Buffer{})
	if err == nil || strings.Count(err.Error(), "nope") != 1 {
		t.Errorf("add ./nope: %v", err)
	}
}

func TestPacks_RejectsAnUnknownSubcommand(t *testing.T) {
	silence(t)
	out, err := runCLI(t, "packs", "bogus")
	if err == nil || !strings.Contains(err.Error(), `unknown command "bogus"`) {
		t.Errorf("packs bogus: err = %v\n%s", err, out)
	}
	if out, err := runCLI(t, "packs"); err != nil || !strings.Contains(out, "Available Commands") {
		t.Errorf("bare packs should print help: err = %v\n%s", err, out)
	}
}

func TestPacksAdd_ALocalPathKeepsItsAtSign(t *testing.T) {
	root := testutil.TempCwd(t)
	writeFile(t, filepath.Join(root, "my@pack", "rules", "r.md"), "---\ndescription: r\n---\nR.\n")

	var out bytes.Buffer
	if err := runPacksAdd(root, "./my@pack", "", &out); err != nil {
		t.Fatalf("add ./my@pack: %v", err)
	}
	lock, err := readPacksLock(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(lock.Packs) != 1 || lock.Packs[0].Name != "my@pack" || lock.Packs[0].Source != "./my@pack" || lock.Packs[0].Ref != "" {
		t.Errorf("lock = %+v, want one pack my@pack from ./my@pack with no ref", lock.Packs)
	}

	// A path with a ref that worked before still installs the folder.
	writeFile(t, filepath.Join(root, "plain", "rules", "r.md"), "---\ndescription: r\n---\nR.\n")
	if err := runPacksAdd(root, "./plain@v1", "", &out); err != nil {
		t.Fatalf("add ./plain@v1: %v", err)
	}
	if !dirExists(filepath.Join(root, packsDir, "plain")) {
		t.Error("./plain@v1 did not install ./plain")
	}
}
