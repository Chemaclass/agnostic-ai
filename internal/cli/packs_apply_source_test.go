package cli

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestPacksApplySource_LoadsAnExplicitlyLinkedPackRoot(t *testing.T) {
	project := t.TempDir()
	pack := t.TempDir()
	writeFile(t, filepath.Join(pack, "mcps", "sample.yaml"), "name: sample\ncommand: fixture-command\n")
	writeFile(t, filepath.Join(pack, "skills", "sample", "SKILL.md"), "---\nname: sample\ndescription: A sample skill\n---\n\nRead the example.\n")
	writeFile(t, filepath.Join(pack, "skills", "sample", "example.txt"), "example\n")
	testutil.SymlinkOrSkip(t, pack, filepath.Join(project, "vendor", "sample-pack"))

	source, err := loadPackApplySource(context.Background(), "./vendor/sample-pack", project)
	if err != nil {
		t.Fatal(err)
	}
	if err := source.close(); err != nil {
		t.Fatal(err)
	}
	if source.name != "sample-pack" || len(source.bundle.MCPs) != 1 || len(source.bundle.Skills) != 1 {
		t.Fatalf("expected the sample pack, server, and skill, got %q with %d servers and %d skills", source.name, len(source.bundle.MCPs), len(source.bundle.Skills))
	}
	asset := filepath.Join(source.bundle.Skills[0].SkillAssetDir(), "example.txt")
	data, err := os.ReadFile(asset)
	if err != nil || string(data) != "example\n" {
		t.Errorf("skill asset = %q, %v", data, err)
	}
}

func TestPacksApplySource_RefusesALinkLeavingTheSelectedPackRoot(t *testing.T) {
	project := t.TempDir()
	pack := t.TempDir()
	other := filepath.Join(t.TempDir(), "sample.yaml")
	writeFile(t, other, "name: sample\ncommand: fixture-command\n")
	testutil.SymlinkOrSkip(t, other, filepath.Join(pack, "mcps", "sample.yaml"))
	testutil.SymlinkOrSkip(t, pack, filepath.Join(project, "vendor", "sample-pack"))

	_, err := loadPackApplySource(context.Background(), "./vendor/sample-pack", project)
	if err == nil || !strings.Contains(err.Error(), "mcps/sample.yaml") || !strings.Contains(err.Error(), "outside the pack folder") {
		t.Errorf("expected the link to be refused, got %v", err)
	}
}

func TestPacksApplySourceIdentity_IdentifiesMissingLocalSources(t *testing.T) {
	project := t.TempDir()
	name, id, err := packApplySourceIdentity("./vendor/sample@pack", project)
	if err != nil || name != "sample@pack" || len(id) != 64 {
		t.Fatalf("name = %q, identity = %q, err = %v", name, id, err)
	}
	for _, variant := range []string{filepath.Join(project, "vendor", "sample@pack"), "file://" + filepath.Join(project, "vendor", "sample@pack")} {
		otherName, otherID, err := packApplySourceIdentity(variant, project)
		if err != nil || otherName != name || otherID != id {
			t.Errorf("name = %q, identity = %q, err = %v", otherName, otherID, err)
		}
	}
}

func TestPacksApplySourceIdentity_RecognizesGitSourceAndRef(t *testing.T) {
	project := t.TempDir()
	name, id, err := packApplySourceIdentity("example.invalid/library/pack.git@v1", project)
	if err != nil || name != "pack" || len(id) != 64 {
		t.Fatalf("name = %q, identity = %q, err = %v", name, id, err)
	}
	_, explicit, err := packApplySourceIdentity("https://example.invalid/library/pack.git@v1", project)
	if err != nil || explicit != id {
		t.Errorf("explicit HTTPS identity = %q, err = %v", explicit, err)
	}
	_, different, err := packApplySourceIdentity("https://example.invalid/library/pack.git@v2", project)
	if err != nil || different == id {
		t.Errorf("different ref identity = %q, err = %v", different, err)
	}
}

func TestPacksApplySourceIdentity_RejectsCredentialsWithoutEchoingThem(t *testing.T) {
	const marker = "fixture-secret"
	for _, source := range []string{
		"https://" + marker + "@example.invalid/library/pack",
		"ssh://git:" + marker + "@example.invalid/library/pack",
		"https://example.invalid/library/pack?token=" + marker,
	} {
		_, _, err := packApplySourceIdentity(source, t.TempDir())
		if err == nil || strings.Contains(err.Error(), marker) {
			t.Errorf("expected a refusal without the source credential, got %v", err)
		}
	}
}

func TestPacksApplySource_CancelledLoadStopsBeforeReading(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := loadPackApplySource(ctx, "./missing-pack", t.TempDir())
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context cancellation, got %v", err)
	}
}

func TestPacksApply_RemoveRejectsForceAndTargets(t *testing.T) {
	for _, args := range [][]string{{"--force"}, {"--targets", "claude"}} {
		_, _, err := runSplit(t, append([]string{"packs", "apply", "./sample-pack", "--remove"}, args...)...)
		if err == nil || !strings.Contains(err.Error(), "remove") || !strings.Contains(err.Error(), strings.TrimPrefix(args[0], "--")) {
			t.Errorf("expected conflicting flags to be refused, got %v", err)
		}
	}
}

// checkoutFixtureRemote returns a checkout of the fixture remote as
// clonePackApplySource leaves one, without its Git folder. The apply
// clone allows only https and ssh, which the file remote is not.
func checkoutFixtureRemote(t *testing.T, remote *gitPackRemote) string {
	t.Helper()
	dest := filepath.Join(t.TempDir(), "source")
	cloneFixtureRemote(t, remote, dest)
	return dest
}

func cloneFixtureRemote(t *testing.T, remote *gitPackRemote, dest string) {
	t.Helper()
	cmd := exec.Command("git", "-c", "protocol.file.allow=always", "clone", "--quiet", "--", "file://"+filepath.ToSlash(remote.dir), dest)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git clone: %v\n%s", err, out)
	}
	if err := os.RemoveAll(filepath.Join(dest, ".git")); err != nil {
		t.Fatal(err)
	}
}

func TestPacksApplySourceIdentity_AGitFolderIsPartOfIdentity(t *testing.T) {
	project := t.TempDir()
	origin, err := parsePackApplyOrigin("github.com/acme/lib//sub/pack@v1", project)
	if err != nil {
		t.Fatal(err)
	}
	if origin.remote != "https://github.com/acme/lib" || origin.ref != "v1" || origin.folder != "sub/pack" || origin.name != "pack" {
		t.Errorf("origin = %+v, want the repository, ref v1, folder sub/pack and the name pack", origin)
	}
	ids := map[string]string{}
	for _, source := range []string{
		"github.com/acme/lib@v1", "github.com/acme/lib//sub/pack@v1", "github.com/acme/lib//other@v1", "github.com/acme/lib//sub/pack@v2", "github.com/acme/lib//sub/pack",
	} {
		_, id, err := packApplySourceIdentity(source, project)
		if err != nil {
			t.Fatalf("%s: %v", source, err)
		}
		if prior, dup := ids[id]; dup {
			t.Errorf("%s and %s share the identity %s", prior, source, id)
		}
		ids[id] = source
	}
	_, withSlash, err := packApplySourceIdentity("github.com/acme/lib//sub/pack/@v1", project)
	if _, same, _ := packApplySourceIdentity("https://github.com/acme/lib//sub/pack@v1", project); err != nil || withSlash != origin.sourceID || same != origin.sourceID {
		t.Errorf("a trailing slash or an explicit scheme changed the identity: %q, %q, want %q (err=%v)", withSlash, same, origin.sourceID, err)
	}
	// A source without a folder keeps the identity it always had, so
	// --remove still finds what an earlier apply wrote.
	_, plain, _ := packApplySourceIdentity("github.com/acme/lib@v1", project)
	if want := fmt.Sprintf("%x", sha256.Sum256([]byte("git\x00https://github.com/acme/lib\x00v1"))); plain != want {
		t.Errorf("identity of a plain source = %s, want %s", plain, want)
	}
}

func TestPacksApply_ABadGitFolderIsRefusedBeforeGitRuns(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, folder := range []string{"../x", "a/../../x", "/etc", `\etc`, "-x", "a/-x", "C:/x", "", "a//b", "./a", `a\..\b`} {
		t.Run(folder, func(t *testing.T) {
			source := "github.com/acme/lib//" + folder
			_, err := loadPackApplySource(t.Context(), source, t.TempDir())
			if err == nil || !strings.HasPrefix(err.Error(), "packs apply: the folder after //") || (folder != "" && strings.Contains(err.Error(), folder)) {
				t.Fatalf("err = %v, want the folder refusal of packs add naming packs apply", err)
			}
			if _, _, err := packApplySourceIdentity(source, t.TempDir()); err == nil {
				t.Errorf("--remove accepts %q", source)
			}
		})
	}
}

func TestPacksApply_ABadGitFolderWritesNothingIntoTheProject(t *testing.T) {
	makePackApplyFixture(t, false)
	before := installedFiles(t, ".")

	out, err := runCLI(t, "packs", "apply", "github.com/acme/lib//../x", "--targets", "claude")

	if err == nil || !strings.Contains(err.Error()+out, "must not hold ..") {
		t.Fatalf("err = %v\n%s, want the folder refusal", err, out)
	}
	if after := installedFiles(t, "."); !slices.Equal(before, after) {
		t.Errorf("a refused apply changed the project: %v, was %v", after, before)
	}
}

func TestPacksApply_ARefBeforeTheGitFolderAsksForTheOtherOrder(t *testing.T) {
	for _, source := range []string{"github.com/acme/lib@v1//sub/pack", "github.com/acme/lib//sub/pack@a//b", "github.com/acme/lib@a//b"} {
		_, err := parsePackApplyOrigin(source, t.TempDir())
		if err == nil || !strings.Contains(err.Error(), "packs apply: write the ref after the folder") {
			t.Errorf("%s: err = %v, want the advice to write the ref after the folder", source, err)
		}
	}
}

func TestPacksApply_ACredentialInAGitFolderSourceIsNotEchoed(t *testing.T) {
	const marker = "fixture-secret"
	for _, source := range []string{
		"https://" + marker + "@example.invalid/lib//sub/pack",
		"https://user:" + marker + "@example.invalid/lib//sub/pack@v1",
		"https://" + marker + "@example.invalid/lib//../x",
		"ssh://git:" + marker + "@example.invalid/lib//sub/pack",
		"https://" + marker + "@example.invalid/lib@v1//sub/pack",
		"https://" + marker + "@example.invalid/lib//",
		"example.invalid/lib//sub/pack?token=" + marker,
		"example.invalid/lib//sub/pack?token=" + marker + "@v1",
		"example.invalid/lib//sub/pack#" + marker,
	} {
		_, err := loadPackApplySource(t.Context(), source, t.TempDir())
		if err == nil || strings.Contains(err.Error(), marker) {
			t.Errorf("%s: err = %v, want a refusal without the credential", source, err)
		}
	}
}

func TestPacksApply_ALocalSourceKeepsADoubleSlash(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "shared", "lib", "sub", "rules", "x.md"), "x\n")
	writeFile(t, filepath.Join(root, "shared", "lib", "-x", "rules", "x.md"), "x\n")
	for _, source := range []string{"./shared/lib//sub", "file://" + filepath.ToSlash(filepath.Join(root, "shared", "lib")) + "//sub"} {
		origin, err := parsePackApplyOrigin(source, root)
		if err != nil || origin.folder != "" || origin.local == "" {
			t.Errorf("%s: origin = %+v, err = %v, want a local folder", source, origin, err)
		}
	}
	// A bare folder is still told to write ./, even with a bad folder.
	t.Chdir(root)
	_, err := loadPackApplySource(t.Context(), "shared/lib//-x", root)
	if err == nil || !strings.Contains(err.Error(), "prefix the local folder with ./") {
		t.Errorf("err = %v, want the advice to write ./", err)
	}
}

func TestPacksApplySource_AGitFolderLoadsOnlyThatFolder(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commitFolder("sub body\n")
	clone := checkoutFixtureRemote(t, remote)
	origin, err := parsePackApplyOrigin("github.com/acme/lib//sub/pack", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	folder, err := selectPackApplyFolder(origin, clone)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := spec.LoadLayered([]spec.Layer{{Name: "pack:pack", Root: folder, Sources: defaultLayerSources(), ReadRoot: folder}})
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.Rules) != 1 || bundle.Rules[0].Name != "x" {
		t.Errorf("rules = %+v, want only x from sub/pack and none from the repository root", bundle.Rules)
	}
}

func TestPacksApply_AGitFolderTheRepositoryLacksIsRefused(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commitFolder("v1")
	clone := checkoutFixtureRemote(t, remote)
	for folder, want := range map[string]string{"sub/missing": "no such folder as the one after //", "README.md": "a file in the repository"} {
		origin, err := parsePackApplyOrigin("github.com/acme/lib//"+folder, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		_, err = selectPackApplyFolder(origin, clone)
		if err == nil || !strings.HasPrefix(err.Error(), "packs apply: ") || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), folder) {
			t.Errorf("%s: err = %v, want a refusal naming packs apply and %q and not the folder", folder, err, want)
		}
	}
}

func TestPacksApply_AGitFolderThatIsALinkOutOfTheRepositoryIsRefused(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commitFolder("v1")
	outside := filepath.Join(t.TempDir(), "outside")
	writeFile(t, filepath.Join(outside, "rules", "x.md"), "x\n")
	remote.linkInRemote("linked", outside)
	clone := checkoutFixtureRemote(t, remote)
	origin, err := parsePackApplyOrigin("github.com/acme/lib//linked", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	_, err = selectPackApplyFolder(origin, clone)

	if err == nil || !strings.HasPrefix(err.Error(), "packs apply: ") || !strings.Contains(err.Error(), "is a link that leads outside the repository") {
		t.Errorf("err = %v, want a refusal of the link naming packs apply", err)
	}
}

func TestPacksApply_ALinkThatLeavesAGitFolderIsRefused(t *testing.T) {
	for name, tc := range map[string]struct{ link, target, want string }{
		"into the repository root": {"sub/pack/rules/leak.md", "../../../rules/root.md", "rules/leak.md is a link that leads outside the pack folder"},
		"out of the repository":    {"sub/pack/rules/leak.md", "../../../../outside.md", "rules/leak.md is a link that leads outside the pack folder"},
		"a dangling spec link":     {"sub/pack/rules/dang.md", "missing.md", "rules/dang.md is a link whose target is missing"},
	} {
		t.Run(name, func(t *testing.T) {
			remote := newGitPackRemote(t)
			remote.commitFolder("v1")
			remote.linkInRemote(tc.link, tc.target)
			clone := checkoutFixtureRemote(t, remote)
			origin, err := parsePackApplyOrigin("github.com/acme/lib//sub/pack", t.TempDir())
			if err != nil {
				t.Fatal(err)
			}

			_, err = selectPackApplyFolder(origin, clone)

			if err == nil || !strings.HasPrefix(err.Error(), "packs apply: ") || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want a refusal naming packs apply and %q", err, tc.want)
			}
		})
	}
}

func TestPacksApply_AGitFolderKeepsALinkInsideIt(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commitFolder("v1")
	remote.linkInRemote("sub/pack/alias", "rules")
	clone := checkoutFixtureRemote(t, remote)
	origin, err := parsePackApplyOrigin("github.com/acme/lib//sub/pack", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := selectPackApplyFolder(origin, clone); err != nil {
		t.Errorf("a link inside the folder was refused: %v", err)
	}
}

// useFixtureRemoteForApply makes the apply clone copy the fixture remote.
func useFixtureRemoteForApply(t *testing.T, remote *gitPackRemote) {
	t.Helper()
	old := packApplyClone
	t.Cleanup(func() { packApplyClone = old })
	packApplyClone = func(_ context.Context, _ packApplyOrigin, dest string) error {
		cloneFixtureRemote(t, remote, dest)
		return nil
	}
}

func TestPacksApply_AGitFolderAppliesOnlyThatFolderAndRemovesIt(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commitFolder("v1")
	writeFile(t, filepath.Join(remote.dir, "mcps", "root.yaml"), "name: root-server\ncommand: root-program\n")
	writeFile(t, filepath.Join(remote.dir, "sub", "pack", "mcps", "demo.yaml"), "name: folder-server\ncommand: folder-program\n")
	writeFile(t, filepath.Join(remote.dir, "sub", "other", "mcps", "demo.yaml"), "name: other-server\ncommand: other-program\n")
	remote.git("add", "-A")
	remote.git("commit", "--quiet", "-m", "mcps")
	useFixtureRemoteForApply(t, remote)
	testutil.TempCwd(t)
	const source = "github.com/acme/lib//sub/pack@v1"

	runPackApplyFixture(t, source, "--targets", "claude")
	got := readFile(t, ".mcp.json")
	if !strings.Contains(got, "folder-server") || strings.Contains(got, "root-server") || strings.Contains(got, "other-server") {
		t.Errorf(".mcp.json = %s, want only the server of sub/pack", got)
	}

	// Another folder of the repository is another source: it finds nothing
	// of the first, which stays applied.
	runPackApplyFixture(t, "github.com/acme/lib//sub/other@v1", "--remove")
	if got := readFile(t, ".mcp.json"); !strings.Contains(got, "folder-server") {
		t.Errorf("--remove of another folder removed the server of sub/pack: %s", got)
	}
	runPackApplyFixture(t, source, "--remove")
	if data, err := os.ReadFile(".mcp.json"); err == nil && strings.Contains(string(data), "folder-server") {
		t.Errorf(".mcp.json = %s, want the server removed", data)
	}
}

func TestPacksApply_AGitFolderRefusesALinkLeavingItAndWritesNothing(t *testing.T) {
	remote := newGitPackRemote(t)
	remote.commitFolder("v1")
	writeFile(t, filepath.Join(remote.dir, "mcps", "root.yaml"), "name: root-server\ncommand: root-program\n")
	writeFile(t, filepath.Join(remote.dir, "sub", "pack", "mcps", "demo.yaml"), "name: folder-server\ncommand: folder-program\n")
	remote.git("add", "-A")
	remote.git("commit", "--quiet", "-m", "mcps")
	remote.linkInRemote("sub/pack/mcps/leak.yaml", "../../../mcps/root.yaml")
	useFixtureRemoteForApply(t, remote)
	testutil.TempCwd(t)
	before := installedFiles(t, ".")

	out, err := runCLI(t, "packs", "apply", "github.com/acme/lib//sub/pack", "--targets", "claude")

	if err == nil || !strings.Contains(err.Error()+out, "mcps/leak.yaml is a link that leads outside the pack folder") {
		t.Fatalf("err = %v\n%s, want a refusal of the link", err, out)
	}
	if after := installedFiles(t, "."); !slices.Equal(before, after) {
		t.Errorf("a refused apply changed the project: %v, was %v", after, before)
	}
}
