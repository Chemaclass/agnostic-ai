//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A folder link no importer opens is held as a link to its folder, so
// the preview opens nothing behind it: not a device folder such as
// /dev/fd, not a pipe, not a folder the user cannot enter. Each preview
// ends as the import does, at once (#4617). Unix only: /dev, pipes and
// folder modes have no Windows form.
func TestImportPreview_OpensNothingBehindAFolderLinkNoImporterOpens(t *testing.T) {
	cases := map[string]func(t *testing.T, root, outside string){
		"link to /dev/fd": func(t *testing.T, root, _ string) {
			t.Helper()
			testutil.SymlinkOrSkip(t, "/dev/fd", filepath.Join(root, "fdl"))
		},
		"link to /dev": func(t *testing.T, root, _ string) {
			t.Helper()
			testutil.SymlinkOrSkip(t, "/dev", filepath.Join(root, "devl"))
		},
		"link to an ignored folder holding a pipe and a locked folder": func(t *testing.T, root, _ string) {
			t.Helper()
			private := filepath.Join(root, "private")
			writeFile(t, filepath.Join(private, "a.md"), "Private notes. "+linkedMarker+"\n")
			if err := syscall.Mkfifo(filepath.Join(private, "pipe"), 0o644); err != nil {
				t.Skip(err)
			}
			lockedFolder(t, filepath.Join(private, "locked"))
			testutil.SymlinkOrSkip(t, "private", filepath.Join(root, "sub"))
		},
		"link out of the project holding a pipe and a locked folder": func(t *testing.T, root, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(outside, "a.md"), "Outside notes. "+linkedMarker+"\n")
			if err := syscall.Mkfifo(filepath.Join(outside, "pipe"), 0o644); err != nil {
				t.Skip(err)
			}
			lockedFolder(t, filepath.Join(outside, "locked"))
			testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(root, "sub"), outside), filepath.Join(root, "sub"))
		},
	}
	for name, build := range cases {
		for _, source := range []string{"codex", "claude", "gemini"} {
			t.Run(name+" "+source, func(t *testing.T) {
				printed, err := previewAndImport(t, func(t *testing.T, root, outside string) {
					t.Helper()
					writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex, gemini]\n")
					writeFile(t, filepath.Join(root, ".gitignore"), "private/\n")
					writeFile(t, filepath.Join(root, "AGENTS.md"), "# Root notes\n")
					writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "A rule.\n")
					build(t, root, outside)
				}, source)
				if err != nil {
					t.Fatalf("preview: %v\n%s", err, printed)
				}
				if strings.Contains(printed, linkedMarker) {
					t.Errorf("the preview printed text from behind the link:\n%s", printed)
				}
			})
		}
	}
}

// lockedFolder makes a folder the user can neither list nor enter, and
// opens it again when the test ends so it can be removed.
func lockedFolder(t *testing.T, dir string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, "x.md"), "Locked.\n")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}
