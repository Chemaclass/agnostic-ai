package cli

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestPacksAdd_SaysReinstalledForAnInstalledPack(t *testing.T) {
	root := testutil.TempCwd(t)
	src := filepath.Join(t.TempDir(), "team")
	writeFile(t, filepath.Join(src, "rules", "x.md"), "---\nname: x\n---\nbody")

	var out bytes.Buffer
	for range 2 {
		if err := runPacksAdd(t.Context(), root, src, "", &out); err != nil {
			t.Fatalf("add: %v", err)
		}
	}
	const hint = "; run agnostic-ai sync to write its specs to your tools\n"
	if got := out.String(); got != "✓ added team"+hint+"✓ reinstalled team"+hint {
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
	err := runPacksAdd(t.Context(), root, "./nope", "", &bytes.Buffer{})
	if err == nil || strings.Count(err.Error(), "nope") != 1 {
		t.Errorf("add ./nope: %v", err)
	}
	if err == nil || err.Error() != "packs add: ./nope does not exist" || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("add ./nope: %v, want a plain message that still is fs.ErrNotExist", err)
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
	if err := runPacksAdd(t.Context(), root, "./my@pack", "", &out); err != nil {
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
	if err := runPacksAdd(t.Context(), root, "./plain@v1", "", &out); err != nil {
		t.Fatalf("add ./plain@v1: %v", err)
	}
	if !projectfs.DirExists(filepath.Join(root, packsDir, "plain")) {
		t.Error("./plain@v1 did not install ./plain")
	}
}

func TestPacksAdd_ALocalPackKeepsExecuteBitsAndDropsItsGitFolder(t *testing.T) {
	root := testutil.TempCwd(t)
	script := filepath.Join("skills", "pk-skill", "scripts", "run.sh")
	writeFile(t, filepath.Join(root, "mypack", "skills", "pk-skill", "SKILL.md"), "---\nname: pk-skill\ndescription: Use to test packs\n---\nBody.\n")
	writeFile(t, filepath.Join(root, "mypack", script), "#!/bin/sh\necho hi\n")
	if err := os.Chmod(filepath.Join(root, "mypack", script), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "mypack", ".git", "HEAD"), "ref: refs/heads/main\n")

	if err := runPacksAdd(t.Context(), root, "./mypack", "", &bytes.Buffer{}); err != nil {
		t.Fatalf("add: %v", err)
	}
	installed := filepath.Join(root, packsDir, "mypack")
	if _, err := os.Lstat(filepath.Join(installed, ".git")); !os.IsNotExist(err) {
		t.Errorf("the installed pack holds a .git folder: %v", err)
	}
	info, err := os.Stat(filepath.Join(installed, script))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		t.Errorf("the installed script lost its execute bits: %v", info.Mode())
	}
	if info, err := os.Stat(filepath.Join(installed, "skills", "pk-skill", "SKILL.md")); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm()&0o111 != 0) {
		t.Errorf("a plain file should stay plain: %v %v", info, err)
	}
}

func TestPacksAdd_ABareLocalFolderAsksForDotSlash(t *testing.T) {
	root := testutil.TempCwd(t)
	writeFile(t, filepath.Join(root, "mypack", "rules", "r.md"), "---\ndescription: r\n---\nR.\n")
	writeFile(t, filepath.Join(root, "my@pack", "rules", "r.md"), "---\ndescription: r\n---\nR.\n")
	// No git on PATH: a clone attempt would fail with another message.
	t.Setenv("PATH", t.TempDir())

	for _, source := range []string{"mypack", "my@pack", "mypack@v1"} {
		want := "./" + strings.TrimSuffix(source, "@v1")
		err := runPacksAdd(t.Context(), root, source, "", &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "is a local folder; write "+want) {
			t.Errorf("add %s: err = %v, want the hint to write %s", source, err, want)
		}
	}
	if _, err := os.Lstat(filepath.Join(root, packsDir)); !os.IsNotExist(err) {
		t.Errorf("a refused add left %s behind: %v", packsDir, err)
	}
}

func TestPacksUpdate_AnUnknownNameFailsWhenNoPackIsInstalled(t *testing.T) {
	root := testutil.TempCwd(t)
	var out bytes.Buffer
	err := runPacksUpdate(t.Context(), root, "nope", false, &out)
	if err == nil || !strings.Contains(err.Error(), `"nope" not installed`) {
		t.Errorf("update nope with no lockfile: err = %v, out = %q", err, out.String())
	}
	if err := runPacksUpdate(t.Context(), root, "", false, &out); err != nil {
		t.Errorf("update with no name and no packs should pass: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, defaultBaseDir)); !os.IsNotExist(err) {
		t.Errorf("update with no pack state changed the project, stat error = %v", err)
	}
}

func TestPacks_QuietPrintsNothingOnSuccess(t *testing.T) {
	root := testutil.TempCwd(t)
	prev := verbosity
	t.Cleanup(func() { verbosity = prev })
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(root, "pk", "rules", "r.md"), "---\ndescription: r\n---\nR.\n")

	for _, args := range [][]string{
		{"packs", "add", "./pk", "-q"},
		{"packs", "update", "-q"},
		{"packs", "update", "pk", "--quiet"},
		{"packs", "remove", "pk", "-q"},
	} {
		out, err := runCLI(t, args...)
		if err != nil || out != "" {
			t.Errorf("%v: err = %v, output = %q, want none", args, err, out)
		}
	}
	if projectfs.DirExists(filepath.Join(root, packsDir, "pk")) {
		t.Error("the quiet remove left the pack installed")
	}
}

func TestPacksList_RejectsAnArgument(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	out, err := runCLI(t, "packs", "list", "extra")
	if err == nil || !strings.Contains(err.Error(), `unknown command "extra" for "agnostic-ai packs list"`) {
		t.Errorf("packs list extra: err = %v\n%s", err, out)
	}
}

func TestPacks_AddAndRemoveNameTheSyncThatFollows(t *testing.T) {
	root := testutil.TempCwd(t)
	writeFile(t, filepath.Join(root, "pk", "rules", "r.md"), "---\ndescription: r\n---\nR.\n")

	var out bytes.Buffer
	if err := runPacksAdd(t.Context(), root, "./pk", "", &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.HasPrefix(got, "✓ added pk; run agnostic-ai sync ") {
		t.Errorf("add printed %q", got)
	}
	out.Reset()
	if err := runPacksRemove(root, "pk", &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.HasPrefix(got, "✓ removed pk; run agnostic-ai sync ") {
		t.Errorf("remove printed %q", got)
	}
}

func TestGitClone_AFailedCloneHidesTheExitStatus(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	silence(t)
	missing := filepath.Join(t.TempDir(), "no-such-repo")
	_, err := gitClone(t.Context(), "file://"+filepath.ToSlash(missing), "", filepath.Join(t.TempDir(), "dest"))
	var exit *exec.ExitError
	if err == nil || !strings.HasPrefix(err.Error(), "git clone of ") || !strings.Contains(err.Error(), "does not appear to be a git repository") || !errors.As(err, &exit) {
		t.Errorf("gitClone of a missing repository: %v", err)
	}
}

func TestPacks_SubcommandHelpHasADescriptionAndExamples(t *testing.T) {
	for _, sub := range []string{"add", "remove", "list", "update"} {
		out, err := runCLI(t, "packs", sub, "--help")
		if err != nil || !strings.Contains(out, "Examples:") || !strings.Contains(out, packsLockfile) {
			t.Errorf("packs %s --help lacks examples or the lockfile name: err = %v\n%s", sub, err, out)
		}
	}
	out, _ := runCLI(t, "packs", "add", "--help")
	for _, want := range []string{"@ref", "git@host:org/repo", "ssh://", "file://", "./folder", "--name"} {
		if !strings.Contains(out, want) {
			t.Errorf("packs add --help does not mention %s:\n%s", want, out)
		}
	}
}

func TestPacksAdd_AMissingNestedPathNeverInstallsItsPrefix(t *testing.T) {
	root := testutil.TempCwd(t)
	writeFile(t, filepath.Join(root, "team", "rules", "r.md"), "---\ndescription: r\n---\nTeam.\n")
	writeFile(t, filepath.Join(root, "mine", "rules", "r.md"), "---\ndescription: r\n---\nMine.\n")
	var out bytes.Buffer
	if err := runPacksAdd(t.Context(), root, "./mine", "rules", &out); err != nil {
		t.Fatal(err)
	}
	lockBefore, err := os.ReadFile(filepath.Join(root, packsLockfile))
	if err != nil {
		t.Fatal(err)
	}

	err = runPacksAdd(t.Context(), root, "./team@work/rules", "", &out)
	if err == nil || !strings.Contains(err.Error(), "./team@work/rules does not exist") {
		t.Fatalf("add ./team@work/rules: err = %v, want the whole path reported missing", err)
	}
	if got, _ := os.ReadFile(filepath.Join(root, packsDir, "rules", "rules", "r.md")); !strings.Contains(string(got), "Mine.") {
		t.Errorf("the failed add replaced the installed pack: %q", got)
	}
	if lockAfter, _ := os.ReadFile(filepath.Join(root, packsLockfile)); !bytes.Equal(lockBefore, lockAfter) {
		t.Errorf("the failed add changed the lockfile:\n%s", lockAfter)
	}
}

func TestPacksAdd_RefusesASourceWithAPasswordBeforeAnyWrite(t *testing.T) {
	root := testutil.TempCwd(t)
	// No git on PATH: the refusal must come before any clone.
	t.Setenv("PATH", t.TempDir())

	for _, source := range []string{
		"https://bot:s3cret@example.com/org/repo",
		"https://bot:s3cret@example.com/org/repo@v1",
		"ssh://bot:s3cret@example.com/org/repo",
	} {
		err := runPacksAdd(t.Context(), root, source, "", &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "password for host example.com") || !strings.Contains(err.Error(), "credential helper") {
			t.Errorf("add of a source with a password: err = %v", err)
		}
		if err != nil && (strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "bot") || strings.Contains(err.Error(), "org/repo")) {
			t.Errorf("the refusal echoes the URL: %v", err)
		}
	}
	for _, path := range []string{packsLockfile, packsDir} {
		if _, err := os.Lstat(filepath.Join(root, path)); !os.IsNotExist(err) {
			t.Errorf("a refused add left %s behind: %v", path, err)
		}
	}

	for _, source := range []string{"git@host:org/repo", "ssh://git@host/org/repo", "github.com/org/repo@v1"} {
		if host, found := sourcePassword(source); found {
			t.Errorf("sourcePassword(%q) found a password for %s", source, host)
		}
	}
}

func TestPacks_ALockedSourceWithAPasswordIsMaskedAndStillUpdates(t *testing.T) {
	root := testutil.TempCwd(t)
	entry := packEntry{Name: "repo", Source: "https://bot:s3cret@example.com/org/repo", Ref: "v1"}
	writeLock(t, root, entry)

	var out bytes.Buffer
	if err := runPacksList(root, &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "repo\thttps://***@example.com/org/repo@v1\n" {
		t.Errorf("list printed %q", got)
	}
	if err := checkLockedEntry(root, entry); err != nil {
		t.Errorf("update refuses a pack that is already installed: %v", err)
	}
	err := checkLockedSource(root, "ftp://bot:s3cret@example.com/org/repo")
	if err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("the refusal of an unsupported source shows its password: %v", err)
	}
}

// Every source form gitSourceURL hands to Git, with and without a
// password and a ref: the check and the mask read the URL Git is given.
func TestSourcePassword_EverySourceFormIsCheckedAndMasked(t *testing.T) {
	root := testutil.TempCwd(t)
	// No git on PATH: a refusal must come before any clone.
	t.Setenv("PATH", t.TempDir())

	for _, c := range []struct {
		source, masked string
		secret         bool
	}{
		{"example.com/org/repo", "", false},
		{"example.com:8443/org/repo", "", false},
		// Over https any user part is a credential: a token is often
		// the user name alone.
		{"s3cretT0KEN@example.com/org/repo", "***@example.com/org/repo", true},
		{"bot:s3cret@example.com/org/repo", "***@example.com/org/repo", true},
		{"bot:s3cret@example.com:8443/org/repo", "***@example.com:8443/org/repo", true},
		{"https://example.com/org/repo", "", false},
		{"https://s3cretT0KEN@example.com/org/repo", "https://***@example.com/org/repo", true},
		{"https://user-s3cret@example.com/org/repo", "https://***@example.com/org/repo", true},
		{"https://s3cret:@example.com/org/repo", "https://***@example.com/org/repo", true},
		{"https://bot:s3cret@example.com/org/repo", "https://***@example.com/org/repo", true},
		{"https://bot:s3@cret@example.com/org/repo", "https://***@example.com/org/repo", true},
		{"HTTPS://s3cretT0KEN@example.com/org/repo", "HTTPS://***@example.com/org/repo", true},
		{"http://s3cretT0KEN@example.com/org/repo", "http://***@example.com/org/repo", true},
		// SSH keeps its user name, printed in full.
		{"ssh://git@example.com/org/repo", "", false},
		{"ssh://git@example.com:22/org/repo", "", false},
		{"ssh://git:s3cret@example.com/org/repo", "ssh://git:***@example.com/org/repo", true},
		{"git@example.com:org/repo", "", false},
	} {
		for _, ref := range []string{"", "@v1", "@feature/x"} {
			source := c.source + ref
			want := source
			if c.secret {
				want = c.masked + ref
			}
			host, found := sourcePassword(source)
			if found != c.secret || (found && !strings.HasPrefix(host, "example.com")) {
				t.Errorf("sourcePassword(%q) = %q, %v; want found = %v", source, host, found, c.secret)
			}
			if got := maskSourcePassword(source); got != want {
				t.Errorf("maskSourcePassword(%q) = %q, want %q", source, got, want)
			}
			if !c.secret {
				continue
			}
			err := runPacksAdd(t.Context(), root, source, "", &bytes.Buffer{})
			if err == nil || !strings.Contains(err.Error(), "user name or password for host example.com") {
				t.Errorf("add %q: err = %v, want the credential refusal", source, err)
			} else if strings.Contains(err.Error(), "cret") || strings.Contains(err.Error(), "bot") || strings.Contains(err.Error(), "org/repo") {
				t.Errorf("add %q: the refusal echoes the source: %v", source, err)
			}

			writeLock(t, root, packEntry{Name: "repo", Source: c.source, Ref: strings.TrimPrefix(ref, "@")})
			var out bytes.Buffer
			if err := runPacksList(root, &out); err != nil || strings.Contains(out.String(), "cret") || !strings.Contains(out.String(), c.masked) {
				t.Errorf("list of a locked %q printed %q, err = %v", c.source, out.String(), err)
			}
			if entry := (packEntry{Name: "repo", Source: c.source}); checkLockedSource(root, c.source) == nil && checkLockedEntry(root, entry) != nil {
				t.Errorf("update refuses the locked %q, which is already installed", c.source)
			}
			if err := os.Remove(filepath.Join(root, packsLockfile)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := os.Lstat(filepath.Join(root, packsDir)); !os.IsNotExist(err) {
		t.Errorf("a refused add left %s behind: %v", packsDir, err)
	}
}

func TestPacksUpdate_ALinkOutOfALocalPackFailsAndKeepsTheInstall(t *testing.T) {
	root := testutil.TempCwd(t)
	pack := filepath.Join(root, "pk")
	writeFile(t, filepath.Join(pack, "rules", "r.md"), "---\ndescription: r\n---\nR.\n")
	// A link that stays inside the pack is copied as before.
	if err := os.Symlink("r.md", filepath.Join(pack, "rules", "alias.md")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	var out bytes.Buffer
	if err := runPacksAdd(t.Context(), root, "./pk", "", &out); err != nil {
		t.Fatalf("add with a link inside the pack: %v", err)
	}
	installed := filepath.Join(root, packsDir, "pk")
	if got, _ := os.ReadFile(filepath.Join(installed, "rules", "alias.md")); !strings.Contains(string(got), "R.") {
		t.Errorf("the link inside the pack was not copied: %q", got)
	}
	lockBefore, err := os.ReadFile(filepath.Join(root, packsLockfile))
	if err != nil {
		t.Fatal(err)
	}

	secret := filepath.Join(t.TempDir(), "secret.txt")
	writeFile(t, secret, "outside the project")
	writeFile(t, filepath.Join(pack, "rules", "r.md"), "---\ndescription: r\n---\nChanged.\n")
	if err := os.Symlink(secret, filepath.Join(pack, "rules", "leak.md")); err != nil {
		t.Fatal(err)
	}

	for name, run := range map[string]func() error{
		"update": func() error { return runPacksUpdate(t.Context(), root, "pk", false, &out) },
		"add":    func() error { return runPacksAdd(t.Context(), root, "./pk", "", &out) },
	} {
		err := run()
		if err == nil || !strings.Contains(err.Error(), "leak.md is a link that leads outside the pack folder") {
			t.Fatalf("%s of a pack with a link out of it: err = %v", name, err)
		}
		if _, err := os.Lstat(filepath.Join(installed, "rules", "leak.md")); !os.IsNotExist(err) {
			t.Errorf("%s copied the linked file: %v", name, err)
		}
		if got, _ := os.ReadFile(filepath.Join(installed, "rules", "r.md")); !strings.Contains(string(got), "R.") {
			t.Errorf("the refused %s replaced the installed pack: %q", name, got)
		}
		if lockAfter, _ := os.ReadFile(filepath.Join(root, packsLockfile)); !bytes.Equal(lockBefore, lockAfter) {
			t.Errorf("the refused %s changed the lockfile:\n%s", name, lockAfter)
		}
		entries, _ := os.ReadDir(filepath.Join(root, packsDir))
		if len(entries) != 1 {
			t.Errorf("the refused %s left staging folders behind: %v", name, entries)
		}
	}
}

func TestPacksList_PrintsAnSSHUserNameInFull(t *testing.T) {
	root := testutil.TempCwd(t)
	writeLock(t, root,
		packEntry{Name: "a", Source: "git@example.com:org/repo", Ref: "v1"},
		packEntry{Name: "b", Source: "ssh://git@example.com/org/repo"},
	)
	var out bytes.Buffer
	if err := runPacksList(root, &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "a\tgit@example.com:org/repo@v1\nb\tssh://git@example.com/org/repo@HEAD\n" {
		t.Errorf("list printed %q", got)
	}
}
