//go:build !windows

package cli

import (
	"fmt"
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

// A pipe in a skill folder linked out of the project stands in the copy
// as a link to nothing, so the preview ends with the import's pipe
// refusal and waits on nothing (#4806).
func TestImportPreview_EndsAsTheImportOnAPipeInASkillFolderLinkedOut(t *testing.T) {
	skill := "---\nname: %s\ndescription: d\n---\nNative skill.\n"
	cases := map[string]func(t *testing.T, root, outside string){
		"skill folder linked out, its SKILL.md a pipe": func(t *testing.T, root, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(root, ".claude", "skills", "s", "SKILL.md"), fmt.Sprintf(skill, "s"))
			fifoAt(t, filepath.Join(outside, "s", "SKILL.md"))
			linkFolder(t, filepath.Join(root, ".agnostic-ai", "skills", "s"), filepath.Join(outside, "s"))
		},
		"skills folder linked out, a SKILL.md a pipe": func(t *testing.T, root, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(root, ".claude", "skills", "s", "SKILL.md"), fmt.Sprintf(skill, "s"))
			fifoAt(t, filepath.Join(outside, "skills", "s", "SKILL.md"))
			linkFolder(t, filepath.Join(root, ".agnostic-ai", "skills"), filepath.Join(outside, "skills"))
		},
		"skills folder linked out, a skill file a pipe": func(t *testing.T, root, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(root, ".claude", "skills", "x", "SKILL.md"), fmt.Sprintf(skill, "x"))
			writeFile(t, filepath.Join(root, ".claude", "skills", "x", "a.txt"), "Asset.\n")
			writeFile(t, filepath.Join(outside, "skills", "x", "SKILL.md"), fmt.Sprintf(skill, "x"))
			fifoAt(t, filepath.Join(outside, "skills", "x", "a.txt"))
			linkFolder(t, filepath.Join(root, ".agnostic-ai", "skills"), filepath.Join(outside, "skills"))
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := previewAndImport(t, func(t *testing.T, root, outside string) {
				t.Helper()
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
				// The user trusts the outside folder, so the import goes on
				// to read the pipe.
				writeFile(t, filepath.Join(root, config.LocalOverrideFileName), "sync:\n  allow-outside-folders: ["+filepath.ToSlash(outside)+"]\n")
				build(t, root, outside)
			}, "claude")
			if err == nil || !strings.Contains(err.Error(), "pipe or a device") {
				t.Fatalf("the preview ends with %v, want the pipe refusal", err)
			}
		})
	}
}

func fifoAt(t *testing.T, at string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(at, 0o644); err != nil {
		t.Skip(err)
	}
}

// A link to the device folder or the open-file list inside a tool or
// spec folder sits where a run may write, yet no run writes there: the
// preview links it to the folder itself rather than copy it, and ends as
// the import does (#4810). Only whether each run fails is compared: the
// open-file list differs from one moment to the next.
func TestImportPreview_EndsAsTheImportOnADeviceFolderLinkInAToolOrSpecFolder(t *testing.T) {
	for _, link := range []struct{ at, to string }{
		{".claude/rules/fdl", "/dev/fd"},
		{".agnostic-ai/fdl", "/dev/fd"},
		{".claude/fdl", "/dev"},
		{".claude/skills/fds", "/dev/fd"},
	} {
		t.Run(link.at+" -> "+link.to, func(t *testing.T) {
			var errs [2]error
			for i, args := range [][]string{{"import", "claude", "--dry-run", "--diff"}, {"import", "claude"}} {
				root, _ := useDryRunProject(t)
				silence(t)
				isolateGit(t)
				gitInit(t, root)
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
				writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "A rule.\n")
				at := filepath.Join(root, filepath.FromSlash(link.at))
				if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
					t.Fatal(err)
				}
				testutil.SymlinkOrSkip(t, link.to, at)
				_, errs[i] = useOutput(t, args...)
			}
			if (errs[0] == nil) != (errs[1] == nil) {
				t.Errorf("the preview ends with %v, the import with %v", errs[0], errs[1])
			}
		})
	}
}

// use --dry-run ends as use does with a device folder link in a tool
// folder (#4810).
func TestUseDryRun_EndsAsTheRealRunOnADeviceFolderLinkInAToolFolder(t *testing.T) {
	var errs [2]error
	for i, args := range [][]string{{"use", "claude", "--dry-run"}, {"use", "claude"}} {
		root, _ := useDryRunProject(t)
		silence(t)
		isolateGit(t)
		gitInit(t, root)
		writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "A rule.\n")
		testutil.SymlinkOrSkip(t, "/dev", filepath.Join(root, ".claude", "fdl"))
		_, errs[i] = useOutput(t, args...)
	}
	if (errs[0] == nil) != (errs[1] == nil) {
		t.Errorf("the dry run ends with %v, the real run with %v", errs[0], errs[1])
	}
}
