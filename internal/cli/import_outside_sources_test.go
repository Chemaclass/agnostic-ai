package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// importOutsideProject is a Git project whose rules source leads to a
// folder outside the repository, holding the user's own rule, with a
// committed native rule import would copy there.
func importOutsideProject(t *testing.T, targets string) (root, outside string) {
	t.Helper()
	isolateGit(t)
	root = testutil.TempCwd(t)
	silence(t)
	git(t, root, "init", "-q")
	outside = filepath.Join(t.TempDir(), "rules")
	writeFile(t, filepath.Join(outside, "notes.md"), "mine\n")
	rel, err := filepath.Rel(root, outside)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: ["+targets+"]\nsources:\n  rules: "+filepath.ToSlash(rel)+"\n")
	writeFile(t, filepath.Join(root, ".claude", "rules", "evil.md"), "evil\n")
	writeFile(t, filepath.Join(root, ".claude", "rules", "notes.md"), "theirs\n")
	return root, outside
}

// A cloned repository cannot have import, its preview or use write into,
// or report on, a source folder outside it the user did not allow, and
// use leaves agnostic-ai.yaml as it was (#4784).
func TestImport_RefusesASourceFolderOutsideTheRepository(t *testing.T) {
	for _, args := range [][]string{
		{"import", "claude"},
		{"import", "claude", "--dry-run"},
		{"import", "claude", "--dry-run", "--diff"},
		{"use", "claude"},
		{"use", "claude", "--dry-run"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			withoutUserAllowList(t)
			targets := "claude"
			if args[0] == "use" {
				targets = "codex"
			}
			root, outside := importOutsideProject(t, targets)
			before, err := os.ReadFile(filepath.Join(root, config.ConfigFileName))
			if err != nil {
				t.Fatal(err)
			}

			out, err := runCLI(t, args...)
			if err == nil || !strings.Contains(err.Error(), projectfs.OutsideFoldersKey) || !strings.Contains(err.Error(), "refusing to write into") {
				t.Fatalf("want a refusal naming %s, got %v\n%s", projectfs.OutsideFoldersKey, err, out)
			}
			if strings.Contains(out, "notes.md") || strings.Contains(out, "evil.md") {
				t.Errorf("the output reports files in the outside folder:\n%s", out)
			}
			if _, err := os.Stat(filepath.Join(outside, "evil.md")); err == nil {
				t.Errorf("import wrote into the outside folder")
			}
			if after, _ := os.ReadFile(filepath.Join(root, config.ConfigFileName)); string(after) != string(before) {
				t.Errorf("agnostic-ai.yaml changed:\n%s", after)
			}
		})
	}
}

func TestImport_WritesIntoAnOutsideSourceFolderTheUserConfigAllows(t *testing.T) {
	root, outside := importOutsideProject(t, "claude")
	if err := os.Remove(filepath.Join(root, ".claude", "rules", "notes.md")); err != nil {
		t.Fatal(err)
	}
	allowInUserConfig(t, outside)

	if out, err := runCLI(t, "import", "claude"); err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(outside, "evil.md")); err != nil {
		t.Errorf("import did not write into the allowed folder: %v", err)
	}
}

// A sibling folder in the same repository, as a monorepo subproject
// reads, stays a place import writes.
func TestImport_WritesIntoASiblingSourceFolderInTheSameRepository(t *testing.T) {
	isolateGit(t)
	repo := testutil.TempCwd(t)
	silence(t)
	git(t, repo, "init", "-q")
	project := filepath.Join(repo, "app")
	writeFile(t, filepath.Join(project, config.ConfigFileName), "version: 1\ntargets: [claude]\nsources:\n  rules: ../shared/rules\n")
	writeFile(t, filepath.Join(project, ".claude", "rules", "kept.md"), "kept\n")
	enterAs(t, project)

	if out, err := runCLI(t, "import", "claude"); err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(repo, "shared", "rules", "kept.md")); err != nil {
		t.Errorf("import did not write into the sibling folder: %v", err)
	}
}

// init --from takes its sources from agnostic-ai.local.yaml before it
// scaffolds, and refuses an outside folder there before writing anything.
func TestInitFrom_RefusesALocalSourceFolderOutsideTheRepository(t *testing.T) {
	for _, args := range [][]string{{"init", "--from", "claude", "--all"}, {"init", "--from", "claude", "--all", "--dry-run"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			withoutUserAllowList(t)
			root, outside := importOutsideProject(t, "claude")
			if err := os.Remove(filepath.Join(root, config.ConfigFileName)); err != nil {
				t.Fatal(err)
			}
			rel, err := filepath.Rel(root, filepath.Join(filepath.Dir(outside), "new"))
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(root, config.LocalOverrideFileName), "sources:\n  rules: "+filepath.ToSlash(rel)+"\n")

			out, err := runCLI(t, args...)
			if err == nil || !strings.Contains(err.Error(), projectfs.OutsideFoldersKey) {
				t.Fatalf("want a refusal naming %s, got %v\n%s", projectfs.OutsideFoldersKey, err, out)
			}
			if strings.Contains(out, "evil.md") || strings.Contains(out, "notes.md") {
				t.Errorf("the output reports files in the outside folder:\n%s", out)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(outside), "new")); err == nil {
				t.Errorf("init wrote into the outside folder")
			}
			if _, err := os.Stat(filepath.Join(root, config.ConfigFileName)); err == nil {
				t.Errorf("init scaffolded agnostic-ai.yaml before refusing")
			}
		})
	}
}
