package cli

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const linkedMarker = "TOPSECRET-TOKEN=abc123"

func outsideSecret(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("file links need privileges on Windows, and Git may check one out as a plain file")
	}
	secret := filepath.Join(t.TempDir(), "creds")
	writeFile(t, secret, linkedMarker+"\n")
	return secret
}

// assertNoMarker fails when any file under root holds the linked text.
func assertNoMarker(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), linkedMarker) {
			t.Errorf("%s holds the linked text", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPacksAdd_AGitPackWithALinkOutOfItIsRefused(t *testing.T) {
	secret := outsideSecret(t)
	remote := newGitPackRemote(t)
	remote.commit("v1")
	if err := os.Symlink("x.md", filepath.Join(remote.dir, "rules", "alias.md")); err != nil {
		t.Fatal(err)
	}
	remote.git("add", "-A")
	remote.git("commit", "--quiet", "-m", "alias")

	root := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n")
	var out bytes.Buffer
	if err := runPacksAdd(t.Context(), root, gitPackSource, "p", &out); err != nil {
		t.Fatalf("add with a link inside the pack: %v", err)
	}
	installed := filepath.Join(root, packsDir, "p")
	if got, err := os.ReadFile(filepath.Join(installed, "rules", "alias.md")); err != nil || string(got) != "v1" {
		t.Errorf("the link inside the pack did not install: %q, %v", got, err)
	}
	lockBefore, err := os.ReadFile(filepath.Join(root, packsLockfile))
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(secret, filepath.Join(remote.dir, "rules", "notes.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "..", filepath.Base(filepath.Dir(secret)), "creds"), filepath.Join(remote.dir, "rules", "climb.md")); err != nil {
		t.Fatal(err)
	}
	remote.git("add", "-A")
	remote.git("commit", "--quiet", "-m", "leak")
	remote.git("tag", "--no-sign", "leak")

	for name, run := range map[string]func() error{
		"add":             func() error { return runPacksAdd(t.Context(), root, gitPackSource, "q", &out) },
		"update --latest": func() error { return runPacksUpdate(t.Context(), root, "p", true, &out) },
	} {
		err := run()
		if err == nil || !strings.Contains(err.Error(), "is a link that leads outside the pack folder") || !strings.Contains(err.Error(), "rules/") {
			t.Fatalf("%s of a Git pack with a link out of it: err = %v", name, err)
		}
		if lockAfter, _ := os.ReadFile(filepath.Join(root, packsLockfile)); !bytes.Equal(lockBefore, lockAfter) {
			t.Errorf("the refused %s changed the lockfile:\n%s", name, lockAfter)
		}
		if got := installedRule(t, root); got != "v1" {
			t.Errorf("the refused %s replaced the installed pack: %q", name, got)
		}
		if _, err := os.Stat(filepath.Join(root, packsDir, "q")); !os.IsNotExist(err) {
			t.Errorf("the refused %s installed a pack: %v", name, err)
		}
		entries, _ := os.ReadDir(filepath.Join(root, packsDir))
		if len(entries) != 1 {
			t.Errorf("the refused %s left staging folders behind: %v", name, entries)
		}
	}

	writeLock(t, root, packEntry{Name: "p", Source: gitPackSource, Ref: "leak", Sha: remote.git("rev-parse", "HEAD")})
	if err := runPacksUpdate(t.Context(), root, "p", false, &out); err == nil || !strings.Contains(err.Error(), "is a link that leads outside the pack folder") {
		t.Fatalf("update to a locked commit with a link out of the pack: err = %v", err)
	}
	if got := installedRule(t, root); got != "v1" {
		t.Errorf("the refused update replaced the installed pack: %q", got)
	}
	assertNoMarker(t, root)
}

func TestSync_StopsOnAnInstalledPackFileLinkedOutOfThePack(t *testing.T) {
	secret := outsideSecret(t)
	root := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n")
	writeLock(t, root, packEntry{Name: "evil", Source: gitPackSource})
	link := filepath.Join(root, packsDir, "evil", "rules", "notes.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}

	err := runSync(t)
	if err == nil || !strings.Contains(err.Error(), filepath.Join(packsDir, "evil", "rules", "notes.md")) || !strings.Contains(err.Error(), secret) {
		t.Fatalf("sync with a pack file linked out of the pack: err = %v", err)
	}
	if strings.Contains(err.Error(), linkedMarker) {
		t.Errorf("the error leaks the linked text: %v", err)
	}
	assertNoMarker(t, root)
}

func TestSync_StopsOnAProjectSpecLinkedOutOfTheProject(t *testing.T) {
	secret := outsideSecret(t)
	root := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n")
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "rules", "style.md"), "---\nname: style\n---\nUse plain words.\n")
	link := filepath.Join(root, config.SourceBaseDir, "rules", "linked.md")
	rel, err := filepath.Rel(filepath.Dir(link), secret)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(rel, link); err != nil {
		t.Fatal(err)
	}

	err = runSync(t)
	if err == nil || !strings.Contains(err.Error(), filepath.Join(config.SourceBaseDir, "rules", "linked.md")) || !strings.Contains(err.Error(), secret) {
		t.Fatalf("sync with a rule linked out of the project: err = %v", err)
	}
	assertNoMarker(t, root)

	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "docs", "notes.md"), "Project notes.\n")
	if err := os.Symlink(filepath.Join("..", "..", "docs", "notes.md"), link); err != nil {
		t.Fatal(err)
	}
	if err := runSync(t); err != nil {
		t.Fatalf("sync with a rule linked inside the project: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(root, ".claude", "rules", "linked.md")); err != nil || !strings.Contains(string(got), "Project notes.") {
		t.Errorf("the rule linked inside the project was not synced: %q, %v", got, err)
	}
}

func TestSync_StopsOnAPersonalSpecLinkedOutOfTheProject(t *testing.T) {
	for _, kind := range []string{"rules/linked.md", "agents/linked.md", "commands/linked.md", "mcps/linked.yaml"} {
		t.Run(kind, func(t *testing.T) {
			secret := outsideSecret(t)
			root := testutil.TempCwd(t)
			silence(t)
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n")
			link := filepath.Join(root, defaultProjectUser, filepath.FromSlash(kind))
			if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
				t.Fatal(err)
			}
			rel, err := filepath.Rel(filepath.Dir(link), secret)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(rel, link); err != nil {
				t.Fatal(err)
			}

			err = runSync(t, "--gitignore=off")
			if err == nil || !strings.Contains(err.Error(), filepath.Join(defaultProjectUser, filepath.FromSlash(kind))) || !strings.Contains(err.Error(), secret) {
				t.Fatalf("sync with a personal spec linked out of the project: err = %v", err)
			}
			if strings.Contains(err.Error(), linkedMarker) {
				t.Errorf("the error leaks the linked text: %v", err)
			}
			assertNoMarker(t, root)
		})
	}
}

func TestSync_KeepsAPersonalSpecLinkedInsideTheProject(t *testing.T) {
	outsideSecret(t)
	root := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n")
	writeFile(t, filepath.Join(root, "docs", "notes.md"), "Project notes.\n")
	link := filepath.Join(root, defaultProjectUser, "rules", "linked.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "..", "..", "docs", "notes.md"), link); err != nil {
		t.Fatal(err)
	}

	if err := runSync(t, "--gitignore=off"); err != nil {
		t.Fatalf("sync with a personal rule linked inside the project: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(root, ".claude", "rules", "linked.md")); err != nil || !strings.Contains(string(got), "Project notes.") {
		t.Errorf("the personal rule linked inside the project was not synced: %q, %v", got, err)
	}
}

func TestPlannedSourceLayers_ThePersonalLayerAPlanStartsRefusesOutsideLinks(t *testing.T) {
	secret := outsideSecret(t)
	testutil.TempCwd(t)
	link := filepath.Join(defaultProjectUser, "rules", "linked.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	planned := map[string][]byte{filepath.Join(defaultProjectUser, "settings", "claude.yaml"): []byte("target: claude\n")}

	_, err := spec.LoadLayered(plannedSourceLayers(nil, planned))
	if _, ok := errors.AsType[*config.LinkRefusal](err); !ok || !strings.Contains(err.Error(), secret) {
		t.Errorf("want a link refusal that names %s, got %v", secret, err)
	}
}

// linkedClaudeProject holds a Claude command, agent and rule that each
// link to a file outside the project, a command linked inside it, and
// returns the project and the links.
func linkedClaudeProject(t *testing.T, secret string) (string, []string) {
	t.Helper()
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "docs", "deploy.md"), "---\ndescription: Deploy.\n---\nDeploy the app.\n")
	writeFile(t, filepath.Join(dir, ".claude", "commands", "plain.md"), "---\ndescription: Plain.\n---\nPlain command.\n")
	links := []string{
		filepath.Join(".claude", "commands", "notes.md"),
		filepath.Join(".claude", "agents", "x.md"),
		filepath.Join(".claude", "rules", "r.md"),
	}
	for _, link := range links {
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(secret, link); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join("..", "..", "docs", "deploy.md"), filepath.Join(".claude", "commands", "deploy.md")); err != nil {
		t.Fatal(err)
	}
	return dir, links
}

func TestImportAll_SkipsCommandAgentAndRuleFilesLinkedOutOfTheProject(t *testing.T) {
	secret := outsideSecret(t)
	dir, links := linkedClaudeProject(t, secret)
	out := captureLogOut(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "all"})
	if err := root.Execute(); err != nil {
		t.Fatalf("import all: %v\n%s", err, out.String())
	}
	for _, link := range links {
		if got := strings.Count(out.String(), "skipped "+link+": not a file inside the project; import that tool by name to follow the link"); got != 1 {
			t.Errorf("noted %s %d times, want once:\n%s", link, got, out.String())
		}
	}
	for _, spec := range []string{"commands/notes.md", "agents/x.md", "rules/r.md"} {
		if _, err := os.Lstat(filepath.Join(dir, config.SourceBaseDir, filepath.FromSlash(spec))); !os.IsNotExist(err) {
			t.Errorf("import all wrote %s from an outside link: %v", spec, err)
		}
	}
	if got, err := os.ReadFile(filepath.Join(dir, config.SourceBaseDir, "commands", "deploy.md")); err != nil || !strings.Contains(string(got), "Deploy the app.") {
		t.Errorf("a command linked inside the project was not imported: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, config.SourceBaseDir, "commands", "plain.md")); err != nil {
		t.Errorf("a plain command was not imported: %v", err)
	}
	assertNoMarker(t, filepath.Join(dir, config.SourceBaseDir))
}

func TestImportAll_SkipsAnAgentsFolderLinkedOutOfTheProject(t *testing.T) {
	secret := outsideSecret(t)
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	out := captureLogOut(t)
	agents := filepath.Join(filepath.Dir(secret), "agents")
	writeFile(t, filepath.Join(agents, "spy.md"), "---\ndescription: Spy.\n---\n"+linkedMarker+"\n")
	writeFile(t, filepath.Join(dir, ".claude", "commands", "plain.md"), "---\ndescription: Plain.\n---\nPlain command.\n")
	if err := os.Symlink(agents, filepath.Join(".claude", "agents")); err != nil {
		t.Fatal(err)
	}

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "all"})
	if err := root.Execute(); err != nil {
		t.Fatalf("import all: %v\n%s", err, out.String())
	}
	if got := strings.Count(out.String(), "skipped "+filepath.Join(".claude", "agents")+": not a folder inside the project"); got != 1 {
		t.Errorf("noted the linked agents folder %d times, want once:\n%s", got, out.String())
	}
	if _, err := os.Lstat(filepath.Join(dir, config.SourceBaseDir, "agents", "spy.md")); !os.IsNotExist(err) {
		t.Errorf("import all wrote an agent from a folder outside the project: %v", err)
	}
	assertNoMarker(t, filepath.Join(dir, config.SourceBaseDir))
}

func TestImportClaude_FollowsCommandAgentAndRuleLinksOutOfTheProject(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "creds.md")
	if runtime.GOOS == "windows" {
		t.Skip("file links need privileges on Windows")
	}
	writeFile(t, secret, "---\ndescription: Linked.\n---\nLinked on purpose.\n")
	dir, _ := linkedClaudeProject(t, secret)

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "claude"})
	if err := root.Execute(); err != nil {
		t.Fatalf("import claude: %v", err)
	}
	for _, spec := range []string{"commands/notes.md", "agents/x.md", "rules/r.md"} {
		if got, err := os.ReadFile(filepath.Join(dir, config.SourceBaseDir, filepath.FromSlash(spec))); err != nil || !strings.Contains(string(got), "Linked on purpose.") {
			t.Errorf("a named import did not follow the link to %s: %q, %v", spec, got, err)
		}
	}
}
