package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const gitPackFolderSource = gitPackSource + "//sub/pack"

func (r *gitPackRemote) commitFolder(body string) string {
	r.t.Helper()
	writeFile(r.t, filepath.Join(r.dir, "README.md"), "library\n")
	writeFile(r.t, filepath.Join(r.dir, "rules", "root.md"), "root\n")
	writeFile(r.t, filepath.Join(r.dir, "sub", "pack", "rules", "x.md"), body)
	r.git("add", "-A")
	r.git("commit", "--quiet", "-m", body)
	return r.git("rev-parse", "HEAD")
}

// serveAs makes the remote answer for url too. Git matches an insteadOf
// rule against the whole URL, user part included.
func (r *gitPackRemote) serveAs(url string) {
	r.t.Helper()
	cfg := os.Getenv("GIT_CONFIG_GLOBAL")
	rules, err := os.ReadFile(cfg)
	if err != nil {
		r.t.Fatal(err)
	}
	local := "file://" + filepath.ToSlash(r.dir)
	if !strings.HasPrefix(filepath.ToSlash(r.dir), "/") {
		local = "file:///" + filepath.ToSlash(r.dir)
	}
	writeFile(r.t, cfg, string(rules)+"\n[url \""+local+"\"]\n\tinsteadOf = "+url+"\n")
}

func installedFiles(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		files = append(files, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	return files
}

func TestSplitSourceFolder(t *testing.T) {
	cases := []struct {
		in, repo, folder, ref string
	}{
		{"https://host/org/repo", "https://host/org/repo", "", ""},
		{"https://host/org/repo//a/b@v1", "https://host/org/repo", "a/b", "v1"},
		{"ssh://git@host/org/repo//a", "ssh://git@host/org/repo", "a", ""},
		{"git@host:org/repo//a@main", "git@host:org/repo", "a", "main"},
		{"github.com/org/repo//a", "github.com/org/repo", "a", ""},
		{"github.com/org/repo.git//a@x/b@feature/y", "github.com/org/repo.git", "a@x/b", "feature/y"},
		{"https://host//org/repo", "https://host//org/repo", "", ""},
		{"./local//x", "./local//x", "", ""},
		{"file:///abs//x", "file:///abs//x", "", ""},
	}
	for _, c := range cases {
		src, ref := splitAddSource(c.in)
		repo, folder, _ := splitSourceFolder(src)
		if repo != c.repo || folder != c.folder || ref != c.ref {
			t.Errorf("%q split into (%q, %q, %q), want (%q, %q, %q)", c.in, repo, folder, ref, c.repo, c.folder, c.ref)
		}
	}
}

func TestDerivePackName_AGitFolderNamesThePack(t *testing.T) {
	for in, want := range map[string]string{
		"github.com/acme/lib//agents/pack":         "pack",
		"git@github.com:acme/lib//agents/pack":     "pack",
		"https://gitlab.com/acme/lib.git//agents/": "agents",
	} {
		if got := derivePackName(in); got != want {
			t.Errorf("derivePackName(%q)=%q, want %q", in, got, want)
		}
	}
}

func TestPacksAdd_AGitFolderInstallsOnlyThatFolder(t *testing.T) {
	remote := newGitPackRemote(t)
	sha := remote.commitFolder("v1")
	root := testutil.TempCwd(t)

	var out bytes.Buffer
	if err := runPacksAdd(t.Context(), root, gitPackFolderSource, "demo", &out); err != nil {
		t.Fatalf("add: %v", err)
	}

	if got := installedFiles(t, filepath.Join(root, packsDir, "demo")); len(got) != 1 || got[0] != "rules/x.md" {
		t.Errorf("installed files = %v, want only rules/x.md", got)
	}
	lock, err := os.ReadFile(filepath.Join(root, packsLockfile))
	if err != nil || !strings.Contains(string(lock), "source: "+gitPackFolderSource+"\n") {
		t.Errorf("lockfile must record the folder in source (err=%v):\n%s", err, lock)
	}
	if entries, _ := os.ReadDir(filepath.Join(root, packsDir)); len(entries) != 1 {
		t.Errorf("packs folder holds %d entries, want only the pack", len(entries))
	}
	var list bytes.Buffer
	if err := runPacksList(root, &list); err != nil {
		t.Fatalf("list: %v", err)
	}
	if want := "demo\t" + gitPackFolderSource + "@HEAD (" + short(sha) + ")\n"; list.String() != want {
		t.Errorf("list = %q, want %q", list.String(), want)
	}
}

func TestPacksAdd_AGitFolderAtARefIsNamedAfterTheFolder(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commitFolder("v1")
	remote.git("tag", "--no-sign", "v1")
	remote.commitFolder("later")
	root := testutil.TempCwd(t)

	var out bytes.Buffer
	if err := runPacksAdd(t.Context(), root, gitPackFolderSource+"@v1", "", &out); err != nil {
		t.Fatalf("add: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(root, packsDir, "pack", "rules", "x.md"))
	if err != nil || string(got) != "v1" {
		t.Errorf("installed %q (err=%v), want the tagged folder under the name pack", got, err)
	}
}

func TestPacksUpdate_AGitFolderIsReinstalledAtTheRecordedCommit(t *testing.T) {
	remote := newGitPackRemote(t)
	pinned := remote.commitFolder("v1")
	root := testutil.TempCwd(t)
	var out bytes.Buffer
	if err := runPacksAdd(t.Context(), root, gitPackFolderSource, "demo", &out); err != nil {
		t.Fatalf("add: %v", err)
	}
	moved := remote.commitFolder("moved")
	installed := filepath.Join(root, packsDir, "demo")

	if err := runPacksUpdate(t.Context(), root, "demo", false, &out); err != nil {
		t.Fatalf("update: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(installed, "rules", "x.md")); string(got) != "v1" {
		t.Errorf("update installed %q, want the recorded commit's v1", got)
	}
	if got := lockedSha(t, root); got != pinned {
		t.Errorf("lock sha = %s, want %s", got, pinned)
	}

	if err := runPacksUpdate(t.Context(), root, "", true, &out); err != nil {
		t.Fatalf("update --latest: %v", err)
	}
	if got := installedFiles(t, installed); len(got) != 1 || got[0] != "rules/x.md" {
		t.Errorf("installed files = %v, want only rules/x.md", got)
	}
	if got, _ := os.ReadFile(filepath.Join(installed, "rules", "x.md")); string(got) != "moved" {
		t.Errorf("update --latest installed %q, want moved", got)
	}
	lock, err := readPacksLock(root)
	if err != nil || len(lock.Packs) != 1 || lock.Packs[0].Sha != moved || lock.Packs[0].Source != gitPackFolderSource {
		t.Errorf("lock = %+v (err=%v), want sha %s and the folder kept in source", lock, err, moved)
	}
}

func TestPacksUpdate_AGitFolderFallsBackToTheRefOverProtocolV0(t *testing.T) {
	remote := newGitPackRemote(t, "[protocol]\n\tversion = 0\n")
	pinned := remote.commitFolder("v1")
	remote.git("tag", "--no-sign", "-a", "-m", "v1", "v1")
	remote.commitFolder("later")
	root := testutil.TempCwd(t)
	writeLock(t, root, packEntry{Name: "demo", Source: gitPackFolderSource, Ref: "v1", Sha: pinned})

	var out bytes.Buffer
	if err := runPacksUpdate(t.Context(), root, "", false, &out); err != nil {
		t.Fatalf("update: %v", err)
	}
	if got := installedFiles(t, filepath.Join(root, packsDir, "demo")); len(got) != 1 || got[0] != "rules/x.md" {
		t.Errorf("installed files = %v, want only rules/x.md", got)
	}
}

func TestPacks_AGitFolderThatLeavesTheRepositoryIsRefusedBeforeAnyWrite(t *testing.T) {
	for _, folder := range []string{"../x", "a/../../x", "/etc", `\etc`, "-x", "a/-x", "C:/x", "", "a//b", "./a", `a\..\b`} {
		t.Run(folder, func(t *testing.T) {
			source := gitPackSource + "//" + folder
			t.Run("add", func(t *testing.T) {
				root := testutil.TempCwd(t)
				var out bytes.Buffer
				err := runPacksAdd(t.Context(), root, source, "demo", &out)
				if err == nil || !strings.Contains(err.Error(), "folder") {
					t.Fatalf("err = %v, want a refusal that names the folder", err)
				}
				if entries, _ := os.ReadDir(root); len(entries) != 0 {
					t.Errorf("a refused add wrote %d entries into the project", len(entries))
				}
			})
			t.Run("update", func(t *testing.T) {
				root := testutil.TempCwd(t)
				writeLock(t, root,
					packEntry{Name: "a-local", Source: "./local"},
					packEntry{Name: "demo", Source: source, Sha: strings.Repeat("0", 40)})
				writeFile(t, filepath.Join(root, "local", "rules", "x.md"), "new\n")
				writeFile(t, filepath.Join(root, packsDir, "a-local", "rules", "x.md"), "old\n")
				var out bytes.Buffer
				err := runPacksUpdate(t.Context(), root, "", false, &out)
				if err == nil || !strings.Contains(err.Error(), "folder") {
					t.Fatalf("err = %v, want a refusal that names the folder", err)
				}
				if got, _ := os.ReadFile(filepath.Join(root, packsDir, "a-local", "rules", "x.md")); string(got) != "old\n" {
					t.Errorf("update changed another pack before refusing the entry: %q", got)
				}
			})
		})
	}
}

func TestPacks_AGitFolderThatIsALinkOutOfTheRepositoryIsRefused(t *testing.T) {
	remote := newGitPackRemote(t)
	testutil.GitCheckoutKeepsLinksOrSkip(t)
	pinned := remote.commitFolder("v1")
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "rules", "secret.md"), "secret\n")
	if err := os.RemoveAll(filepath.Join(remote.dir, "sub", "pack")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(remote.dir, "sub", "pack")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	remote.git("add", "-A")
	remote.git("commit", "--quiet", "-m", "link")
	if remote.git("ls-files", "-s", "sub/pack")[:6] != "120000" {
		t.Skip("this Git does not record links")
	}

	t.Run("add", func(t *testing.T) {
		root := testutil.TempCwd(t)
		var out bytes.Buffer
		err := runPacksAdd(t.Context(), root, gitPackFolderSource, "demo", &out)
		if err == nil || !strings.Contains(err.Error(), "outside the repository") {
			t.Fatalf("err = %v, want a refusal of the link", err)
		}
		if _, err := os.Stat(filepath.Join(root, packsDir, "demo")); !os.IsNotExist(err) {
			t.Errorf("a refused add installed the pack, stat err=%v", err)
		}
		if _, err := os.Stat(filepath.Join(root, packsLockfile)); !os.IsNotExist(err) {
			t.Errorf("a refused add wrote the lockfile, stat err=%v", err)
		}
	})

	linked := remote.git("rev-parse", "HEAD")
	for name, latest := range map[string]bool{"update keeps the installed pack": false, "update --latest keeps the installed pack": true} {
		t.Run(name, func(t *testing.T) {
			root := testutil.TempCwd(t)
			sha := linked
			if latest {
				sha = pinned
			}
			writeLock(t, root, packEntry{Name: "demo", Source: gitPackFolderSource, Sha: sha})
			writeFile(t, filepath.Join(root, packsDir, "demo", "rules", "x.md"), "installed\n")
			before, _ := os.ReadFile(filepath.Join(root, packsLockfile))

			var out bytes.Buffer
			err := runPacksUpdate(t.Context(), root, "", latest, &out)
			if err == nil || !strings.Contains(err.Error(), "outside the repository") || strings.Contains(err.Error(), "--latest") {
				t.Fatalf("err = %v, want a refusal of the link with no advice to fetch again", err)
			}
			if got := installedFiles(t, filepath.Join(root, packsDir, "demo")); len(got) != 1 || got[0] != "rules/x.md" {
				t.Errorf("installed files = %v, want the pack as it was", got)
			}
			if after, _ := os.ReadFile(filepath.Join(root, packsLockfile)); !bytes.Equal(before, after) {
				t.Errorf("lockfile changed after a refused update:\n%s", after)
			}
			if entries, _ := os.ReadDir(filepath.Join(root, packsDir)); len(entries) != 1 {
				t.Errorf("a refused update left %d entries in the packs folder, want only the pack", len(entries))
			}
		})
	}
}

func TestPacksAdd_AGitFolderKeepsALinkedFolderInsideIt(t *testing.T) {
	remote := newGitPackRemote(t)
	testutil.GitCheckoutKeepsLinksOrSkip(t)
	remote.commitFolder("v1")
	if err := os.Symlink("rules", filepath.Join(remote.dir, "sub", "pack", "alias")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	remote.git("add", "-A")
	remote.git("commit", "--quiet", "-m", "link")
	if remote.git("ls-files", "-s", "sub/pack/alias")[:6] != "120000" {
		t.Skip("this Git does not record links")
	}
	root := testutil.TempCwd(t)

	var out bytes.Buffer
	if err := runPacksAdd(t.Context(), root, gitPackFolderSource, "demo", &out); err != nil {
		t.Fatalf("add: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, packsDir, "demo", "alias", "x.md"))
	if err != nil || string(got) != "v1" {
		t.Errorf("read through the linked folder: %q, %v", got, err)
	}
}

func TestPacksAdd_AGitFolderIsRecordedWithoutItsTrailingSlash(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commitFolder("v1")
	root := testutil.TempCwd(t)

	var out bytes.Buffer
	if err := runPacksAdd(t.Context(), root, gitPackFolderSource+"/", "", &out); err != nil {
		t.Fatalf("add: %v", err)
	}
	lock, err := readPacksLock(root)
	if err != nil || len(lock.Packs) != 1 || lock.Packs[0].Source != gitPackFolderSource || lock.Packs[0].Name != "pack" {
		t.Errorf("lock = %+v (err=%v), want source %s under the name pack", lock, err, gitPackFolderSource)
	}
}

func TestPacksAdd_ARefBeforeTheFolderAsksForTheOtherOrder(t *testing.T) {
	root := testutil.TempCwd(t)

	var out bytes.Buffer
	err := runPacksAdd(t.Context(), root, gitPackSource+"@v1//sub/pack", "demo", &out)

	if err == nil || !strings.Contains(err.Error(), "ref after the folder") {
		t.Fatalf("err = %v, want one that asks for repo//folder@ref", err)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Errorf("a refused add wrote %d entries into the project", len(entries))
	}
}

func TestPacksAdd_AFileLinkOutOfAGitFolderIsRefused(t *testing.T) {
	remote := newGitPackRemote(t)
	testutil.GitCheckoutKeepsLinksOrSkip(t)
	remote.commitFolder("v1")
	if err := os.Symlink(filepath.Join("..", "..", "..", "README.md"), filepath.Join(remote.dir, "sub", "pack", "rules", "leak.md")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	remote.git("add", "-A")
	remote.git("commit", "--quiet", "-m", "link")
	if remote.git("ls-files", "-s", "sub/pack/rules/leak.md")[:6] != "120000" {
		t.Skip("this Git does not record links")
	}
	root := testutil.TempCwd(t)

	var out bytes.Buffer
	err := runPacksAdd(t.Context(), root, gitPackFolderSource, "demo", &out)

	if err == nil || !strings.Contains(err.Error(), "rules/leak.md") || !strings.Contains(err.Error(), "example.test/***") {
		t.Fatalf("err = %v, want a refusal that names the link and the masked source", err)
	}
	if _, err := os.Stat(filepath.Join(root, packsDir, "demo")); !os.IsNotExist(err) {
		t.Errorf("a refused add installed the pack, stat err=%v", err)
	}
}

func TestPacksAdd_AGitFolderTheRepositoryLacksIsNamed(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commitFolder("v1")
	root := testutil.TempCwd(t)

	var out bytes.Buffer
	err := runPacksAdd(t.Context(), root, gitPackSource+"//sub/missing", "demo", &out)

	if err == nil || !strings.Contains(err.Error(), "no such folder as the one after //") || strings.Contains(err.Error(), "sub/missing") || strings.Contains(err.Error(), packStagePrefix) {
		t.Fatalf("err = %v, want one that names no folder and no staging path", err)
	}
}

func TestPacksUpdate_AnInterruptedGitFolderInstallIsCleanedUp(t *testing.T) {
	root := testutil.TempCwd(t)
	stage := filepath.Join(root, packsDir, packStagePrefix+"123456")
	writeFile(t, filepath.Join(stage, packStageRepoDir, "README.md"), "library\n")
	writeFile(t, filepath.Join(stage, "new", "rules", "x.md"), "v1\n")
	writeFile(t, filepath.Join(root, "local", "rules", "x.md"), "v1\n")
	writeLock(t, root, packEntry{Name: "local", Source: "./local"})

	var out bytes.Buffer
	if err := runPacksUpdate(t.Context(), root, "", false, &out); err != nil {
		t.Fatalf("update: %v", err)
	}
	if _, err := os.Stat(stage); !os.IsNotExist(err) {
		t.Errorf("the interrupted staging folder is still there, stat err=%v", err)
	}
}

func TestPacksAdd_ALinkThatLeavesAGitPackOnceInstalledIsRefused(t *testing.T) {
	for name, tc := range map[string]struct{ source, link, target string }{
		"folder pack, back through its own path":   {gitPackFolderSource, "sub/pack/rules/leak.md", "../../pack/rules/x.md"},
		"root pack, back through the staging name": {gitPackSource, "rules/leak.md", "../../new/rules/root.md"},
	} {
		t.Run(name, func(t *testing.T) {
			remote := newGitPackRemote(t)
			testutil.GitCheckoutKeepsLinksOrSkip(t)
			remote.commitFolder("v1")
			if err := os.Symlink(filepath.FromSlash(tc.target), filepath.Join(remote.dir, filepath.FromSlash(tc.link))); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			remote.git("add", "-A")
			remote.git("commit", "--quiet", "-m", "link")
			if remote.git("ls-files", "-s", tc.link)[:6] != "120000" {
				t.Skip("this Git does not record links")
			}
			root := testutil.TempCwd(t)

			var out bytes.Buffer
			err := runPacksAdd(t.Context(), root, tc.source, "demo", &out)

			if err == nil || !strings.Contains(err.Error(), "rules/leak.md is a link that leads outside the pack folder") {
				t.Fatalf("err = %v, want a refusal that names the link", err)
			}
			if _, err := os.Stat(filepath.Join(root, packsDir, "demo")); !os.IsNotExist(err) {
				t.Errorf("a refused add installed the pack, stat err=%v", err)
			}
		})
	}
}

func TestPacksAdd_ALinkThatLeavesAGitPackThroughALinkedFolderIsRefused(t *testing.T) {
	// "here/.." is the folder above the pack on disk, yet its text reads
	// as the pack itself, so each link below stays inside by its text and
	// lands inside while the pack is staged.
	for name, tc := range map[string]struct {
		source, here, leak, target string
	}{
		"folder pack": {gitPackFolderSource, "sub/pack/here", "sub/pack/rules/leak.md", "../here/../pack/here/../../sub/pack/rules/x.md"},
		"root pack":   {gitPackSource, "here", "rules/leak.md", "../here/../new/rules/root.md"},
		// The pack has no folder "cache". sync reads a missing part as a
		// plain name, so it would refuse this link once installed.
		"folder pack, past a folder it lacks": {gitPackFolderSource, "sub/pack/here", "sub/pack/rules/leak.md", "../here/cache/../../pack/here/../../sub/pack/rules/x.md"},
	} {
		t.Run(name, func(t *testing.T) {
			remote := newGitPackRemote(t)
			testutil.GitCheckoutKeepsLinksOrSkip(t)
			remote.commitFolder("v1")
			if err := os.Symlink(".", filepath.Join(remote.dir, filepath.FromSlash(tc.here))); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			if err := os.Symlink(filepath.FromSlash(tc.target), filepath.Join(remote.dir, filepath.FromSlash(tc.leak))); err != nil {
				t.Fatal(err)
			}
			remote.git("add", "-A")
			remote.git("commit", "--quiet", "-m", "link")
			if remote.git("ls-files", "-s", tc.leak)[:6] != "120000" {
				t.Skip("this Git does not record links")
			}
			root := testutil.TempCwd(t)

			var out bytes.Buffer
			err := runPacksAdd(t.Context(), root, tc.source, "", &out)

			if err == nil || !strings.Contains(err.Error(), "rules/leak.md is a link that leads outside the pack folder") {
				t.Fatalf("err = %v, want a refusal that names the link", err)
			}
			if entries, _ := os.ReadDir(filepath.Join(root, packsDir)); len(entries) != 0 {
				t.Errorf("a refused add left %d entries in the packs folder", len(entries))
			}
		})
	}
}

func TestPacksAdd_ABadGitFolderIsNamedBeforeThePackNameIsDerived(t *testing.T) {
	for _, folder := range []string{"", "..", ".hidden/.."} {
		t.Run(folder, func(t *testing.T) {
			root := testutil.TempCwd(t)

			var out bytes.Buffer
			err := runPacksAdd(t.Context(), root, gitPackSource+"//"+folder, "", &out)

			if err == nil || !strings.Contains(err.Error(), "after //") {
				t.Fatalf("err = %v, want a refusal of the folder after //", err)
			}
		})
	}
}

func TestPacksUpdate_ARefusedSchemeIsNamedWithoutItsPath(t *testing.T) {
	root := testutil.TempCwd(t)
	source := "git://example.test/acme/lib//agents/pack"
	writeLock(t, root, packEntry{Name: "demo", Source: source, Sha: strings.Repeat("0", 40)})

	var out bytes.Buffer
	err := runPacksUpdate(t.Context(), root, "", false, &out)

	if err == nil || !strings.Contains(err.Error(), "source git://example.test/***:") || strings.Contains(err.Error(), "acme") {
		t.Fatalf("err = %v, want a refusal that names the scheme and host only", err)
	}
}

func TestPacksAdd_AGitPackKeepsLinksThatStayInsideIt(t *testing.T) {
	for name, tc := range map[string]struct {
		source string
		links  [][2]string
		read   string
		want   string
	}{
		// "deep/../../../rules/root.md" reads as leaving the pack, yet
		// deep points three folders down, so it never does.
		"through a linked folder and back up": {gitPackSource, [][2]string{
			{"deep", "sub/pack/rules"},
			{"shared.md", "deep/../../../rules/root.md"},
		}, "shared.md", "root\n"},
		"a long chain of links": {gitPackFolderSource, [][2]string{
			{"sub/pack/l0", "l1"}, {"sub/pack/l1", "l2"}, {"sub/pack/l2", "l3"}, {"sub/pack/l3", "l4"},
			{"sub/pack/l4", "l5"}, {"sub/pack/l5", "l6"}, {"sub/pack/l6", "l7"}, {"sub/pack/l7", "l8"},
			{"sub/pack/l8", "l9"}, {"sub/pack/l9", "rules/x.md"},
		}, "l0", "v1"},
	} {
		t.Run(name, func(t *testing.T) {
			remote := newGitPackRemote(t)
			testutil.GitCheckoutKeepsLinksOrSkip(t)
			remote.commitFolder("v1")
			for _, link := range tc.links {
				if err := os.Symlink(filepath.FromSlash(link[1]), filepath.Join(remote.dir, filepath.FromSlash(link[0]))); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			}
			remote.git("add", "-A")
			remote.git("commit", "--quiet", "-m", "links")
			if remote.git("ls-files", "-s", tc.links[0][0])[:6] != "120000" {
				t.Skip("this Git does not record links")
			}
			root := testutil.TempCwd(t)

			var out bytes.Buffer
			if err := runPacksAdd(t.Context(), root, tc.source, "demo", &out); err != nil {
				t.Fatalf("add: %v", err)
			}
			got, err := os.ReadFile(filepath.Join(root, packsDir, "demo", filepath.FromSlash(tc.read)))
			if err != nil || string(got) != tc.want {
				t.Errorf("read through %s: %q, %v, want %q", tc.read, got, err, tc.want)
			}
		})
	}
}

func TestPacksUpdate_ARefusedGitFolderHidesTheCredentialOfItsSource(t *testing.T) {
	const secret = "TOKENABC"
	for name, folder := range map[string]string{
		"a folder the repository lacks": "sub/missing",
		"a file":                        "README.md",
		"a link that leaves the folder": "sub/pack",
	} {
		t.Run(name, func(t *testing.T) {
			remote := newGitPackRemote(t)
			remote.commitFolder("v1")
			if folder == "sub/pack" {
				// Only this case needs a real link in the clone; the others
				// are refused for the folder alone, so they never skip.
				testutil.GitCheckoutKeepsLinksOrSkip(t)
				if err := os.Symlink(filepath.Join("..", "..", "..", "README.md"), filepath.Join(remote.dir, "sub", "pack", "rules", "leak.md")); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
				remote.git("add", "-A")
				remote.git("commit", "--quiet", "-m", "link")
				if remote.git("ls-files", "-s", "sub/pack/rules/leak.md")[:6] != "120000" {
					t.Skip("this Git does not record links")
				}
			}
			remote.serveAs("https://" + secret + "@" + gitPackSource)
			root := testutil.TempCwd(t)
			writeLock(t, root, packEntry{Name: "demo", Source: "https://" + secret + "@" + gitPackSource + "//" + folder})

			var out bytes.Buffer
			err := runPacksUpdate(t.Context(), root, "", false, &out)

			if err == nil || !strings.Contains(err.Error(), "https://***@example.test/***") {
				t.Fatalf("err = %v, want a refusal that names the source with its user part hidden", err)
			}
			if strings.Contains(err.Error()+out.String(), secret) {
				t.Errorf("the refusal prints the credential: %v\n%s", err, out.String())
			}
		})
	}
}

func TestPacksAdd_ABareLocalFolderWithABadGitFolderStillAsksForDotSlash(t *testing.T) {
	root := testutil.TempCwd(t)
	writeFile(t, filepath.Join(root, "shared", "lib", "-x", "rules", "x.md"), "v1\n")

	var out bytes.Buffer
	err := runPacksAdd(t.Context(), root, "shared/lib//-x", "", &out)

	if err == nil || !strings.Contains(err.Error(), "is a local folder; write ./shared/lib//-x") {
		t.Fatalf("err = %v, want the advice to write ./", err)
	}
}

func TestCheckClonedPackLinks_ALinkPastThePathLengthLimitIsRefused(t *testing.T) {
	limit := map[string]int{"darwin": 1024, "linux": 4096}[runtime.GOOS]
	if limit == 0 {
		t.Skip("the path length limit of this system is not known here")
	}
	pack := t.TempDir()
	// The folder's path stays under the limit and the link's passes it,
	// as a staged pack's can when the installed one is short enough.
	dir := pack
	for need := limit - 100 - len(pack); need > 1; {
		part := min(need-1, 200)
		dir = filepath.Join(dir, strings.Repeat("d", part))
		need -= part + 1
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.md")
	writeFile(t, outside, "secret\n")
	testutil.Chdir(t, dir)
	if err := os.Symlink(outside, strings.Repeat("n", 200)+".md"); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	err := checkClonedPackLinks(gitPackSource, pack)

	if err == nil || !strings.Contains(err.Error(), "is a link that cannot be read") {
		t.Fatalf("err = %v, want a refusal of the link that cannot be checked", err)
	}
	if strings.Contains(err.Error(), pack) {
		t.Errorf("the refusal names the folder the pack is staged in: %v", err)
	}
}

func TestCheckSourceFolder_AQueryOrFragmentIsRefusedWithoutPrintingIt(t *testing.T) {
	const marker = "fixture-secret"
	for _, folder := range []string{"agents/pack?token=" + marker, "agents/pack#" + marker, "agents?" + marker + "/pack", "?" + marker} {
		err := checkSourceFolder(folder)
		if err == nil || strings.Contains(err.Error(), marker) {
			t.Errorf("checkSourceFolder(%q) = %v, want a refusal without the query", folder, err)
		}
	}
}

func TestPacks_AQueryAfterTheGitFolderIsRefusedBeforeGitRunsAndNeverPrinted(t *testing.T) {
	const marker = "fixture-secret"
	for _, suffix := range []string{"?token=" + marker, "#" + marker, "?token=" + marker + "@v1"} {
		source := gitPackSource + "//agents/pack" + suffix
		t.Run("add"+suffix, func(t *testing.T) {
			root := testutil.TempCwd(t)
			var out bytes.Buffer
			err := runPacksAdd(t.Context(), root, source, "demo", &out)
			if err == nil || !strings.Contains(err.Error(), "after //") {
				t.Fatalf("err = %v, want a refusal of the folder", err)
			}
			if strings.Contains(err.Error()+out.String(), marker) {
				t.Errorf("the refusal prints the query: %v\n%s", err, out.String())
			}
			if strings.Contains(out.String(), "Cloning") {
				t.Errorf("Git ran before the refusal:\n%s", out.String())
			}
		})
		t.Run("update"+suffix, func(t *testing.T) {
			root := testutil.TempCwd(t)
			writeLock(t, root, packEntry{Name: "demo", Source: source, Sha: strings.Repeat("0", 40)})
			var out bytes.Buffer
			err := runPacksUpdate(t.Context(), root, "", false, &out)
			if err == nil || !strings.Contains(err.Error(), "after //") {
				t.Fatalf("err = %v, want a refusal of the folder", err)
			}
			if strings.Contains(err.Error()+out.String(), marker) {
				t.Errorf("the refusal prints the query: %v\n%s", err, out.String())
			}
		})
	}
}

func TestPacksAdd_AQueryInTheRefIsRefusedBeforeGitRunsAndNeverPrinted(t *testing.T) {
	const marker = "fixture-secret"
	root := testutil.TempCwd(t)
	var out bytes.Buffer
	err := runPacksAdd(t.Context(), root, gitPackSource+"//agents/pack@v1?token="+marker, "demo", &out)
	if err == nil || strings.Contains(err.Error()+out.String(), marker) {
		t.Fatalf("err = %v\n%s, want a refusal without the query", err, out.String())
	}
	if strings.Contains(out.String(), "Cloning") {
		t.Errorf("Git ran before the refusal:\n%s", out.String())
	}
}
