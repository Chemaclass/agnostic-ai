package emit

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const importSecret = "TOPSECRET-TOKEN=abc123"

// importProject is a project in a "project" folder, the working folder,
// beside a secret file outside it.
func importProject(t *testing.T) (root, secret string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("file links need privileges on Windows")
	}
	base := t.TempDir()
	secret = filepath.Join(base, "secret", "creds")
	testutil.WriteFile(t, secret, importSecret+"\n")
	root = filepath.Join(base, "project")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, root)
	return root, secret
}

func TestApplyImportMode_InlineRefusesAnImportLinkedOutOfTheProject(t *testing.T) {
	for name, tc := range map[string]struct {
		ref  string
		make func(t *testing.T, root, secret string)
	}{
		"a file linked out": {"docs/x.md", func(t *testing.T, root, secret string) {
			t.Helper()
			testutil.SymlinkOrSkip(t, secret, filepath.Join(root, "docs", "x.md"))
		}},
		"a file linked out by a relative link": {"docs/x.md", func(t *testing.T, root, _ string) {
			t.Helper()
			testutil.SymlinkOrSkip(t, "../../secret/creds", filepath.Join(root, "docs", "x.md"))
		}},
		"a file in a folder linked out": {"docs/out/creds", func(t *testing.T, root, secret string) {
			t.Helper()
			testutil.SymlinkOrSkip(t, filepath.Dir(secret), filepath.Join(root, "docs", "out"))
		}},
		"a path that climbs out through a linked folder": {"docs/out/../secret/creds", func(t *testing.T, root, secret string) {
			t.Helper()
			testutil.SymlinkOrSkip(t, filepath.Dir(secret), filepath.Join(root, "docs", "out"))
		}},
		"a path back into the project through a link": {"../project/docs/x.md", func(t *testing.T, root, secret string) {
			t.Helper()
			testutil.SymlinkOrSkip(t, secret, filepath.Join(root, "docs", "x.md"))
		}},
		"a file linked into a Git folder": {"docs/x.md", func(t *testing.T, root, _ string) {
			t.Helper()
			testutil.WriteFile(t, filepath.Join(root, ".git", "config"), importSecret+"\n")
			testutil.SymlinkOrSkip(t, "../.git/config", filepath.Join(root, "docs", "x.md"))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			root, secret := importProject(t)
			tc.make(t, root, secret)

			got, err := ApplyImportMode("# Project\n\n@"+tc.ref+"\n", ImportModeInline)
			if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok {
				t.Fatalf("want a link refusal, got %v\n%s", err, got)
			}
			if !strings.Contains(err.Error(), "refusing to read "+tc.ref) || strings.Contains(err.Error(), "changed while") {
				t.Errorf("the refusal does not say where the import leads: %v", err)
			}
			if strings.Contains(err.Error(), importSecret) || strings.Contains(got, importSecret) {
				t.Errorf("the linked text leaked: %v\n%s", err, got)
			}
		})
	}
}

// A case-insensitive file system reaches the project under another
// spelling of its folder, which must not hide a link inside it.
func TestApplyImportMode_InlineRefusesALinkReachedByAnotherSpellingOfTheProject(t *testing.T) {
	root, secret := importProject(t)
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "PROJECT")); err != nil {
		t.Skip("the file system tells letter case apart")
	}
	testutil.SymlinkOrSkip(t, filepath.Dir(secret), filepath.Join(root, "docs", "out"))

	got, err := ApplyImportMode("@../PROJECT/docs/out/creds\n", ImportModeInline)
	if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok {
		t.Fatalf("want a link refusal, got %v\n%s", err, got)
	}
}

func TestApplyImportMode_InlineKeepsImportsWithoutALinkOut(t *testing.T) {
	for name, tc := range map[string]struct {
		ref  func(root, secret string) string
		make func(t *testing.T, root, secret string)
	}{
		"a path that climbs out": {func(_, _ string) string { return "../secret/creds" }, nil},
		"an absolute path":       {func(_, secret string) string { return secret }, nil},
		"a file linked inside the project": {func(_, _ string) string { return "docs/x.md" }, func(t *testing.T, root, _ string) {
			t.Helper()
			testutil.WriteFile(t, filepath.Join(root, "notes.md"), importSecret+"\n")
			testutil.SymlinkOrSkip(t, "../notes.md", filepath.Join(root, "docs", "x.md"))
		}},
		"a path that climbs back through a link inside the project": {func(_, _ string) string { return "docs/out/../notes.md" }, func(t *testing.T, root, _ string) {
			t.Helper()
			testutil.WriteFile(t, filepath.Join(root, "sub", "notes.md"), importSecret+"\n")
			testutil.SymlinkOrSkip(t, "../sub/inner", filepath.Join(root, "docs", "out"))
			if err := os.MkdirAll(filepath.Join(root, "sub", "inner"), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		"a path outside the project through a link outside it": {func(_, _ string) string { return "../alias/creds" }, func(t *testing.T, root, secret string) {
			t.Helper()
			testutil.SymlinkOrSkip(t, filepath.Dir(secret), filepath.Join(filepath.Dir(root), "alias"))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			root, secret := importProject(t)
			// A path that leaves a project in a repository must name a
			// file Git tracks.
			for _, cmd := range [][]string{{root, "init", "-q"}, {filepath.Dir(secret), "init", "-q"}, {filepath.Dir(secret), "add", filepath.Base(secret)}} {
				if out, err := exec.Command("git", append([]string{"-C"}, cmd...)...).CombinedOutput(); err != nil {
					t.Skipf("git %v: %v\n%s", cmd, err, out)
				}
			}
			if tc.make != nil {
				tc.make(t, root, secret)
			}
			got, err := ApplyImportMode("@"+tc.ref(root, secret)+"\n", ImportModeInline)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, importSecret) {
				t.Errorf("inline did not embed the file:\n%s", got)
			}
		})
	}
}
