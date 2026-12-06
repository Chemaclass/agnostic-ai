//go:build !windows

package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// readOnlyLayouts are projects with a folder or file the user cannot
// write. Each sets modes last, the deepest path first.
var readOnlyLayouts = []struct {
	name, tool string
	files      map[string]string
	modes      map[string]fs.FileMode
}{
	{name: "rules folder", tool: "claude",
		files: map[string]string{".claude/rules/x.md": "Rule x\n", ".agnostic-ai/rules/keep.md": "Keep.\n"},
		modes: map[string]fs.FileMode{".agnostic-ai/rules": 0o500}},
	{name: "spec folder", tool: "claude",
		files: map[string]string{".claude/rules/x.md": "Rule x\n", ".agnostic-ai/rules/keep.md": "Keep.\n"},
		modes: map[string]fs.FileMode{".agnostic-ai": 0o500}},
	{name: "spec folder with a lock file", tool: "claude",
		files: map[string]string{".claude/rules/x.md": "Rule x\n", ".agnostic-ai/rules/keep.md": "Keep.\n", ".agnostic-ai/" + projectLockName: ""},
		modes: map[string]fs.FileMode{".agnostic-ai": 0o500}},
	{name: "lock file", tool: "claude",
		files: map[string]string{".claude/rules/x.md": "Rule x\n", ".agnostic-ai/" + projectLockName: ""},
		modes: map[string]fs.FileMode{".agnostic-ai/" + projectLockName: 0o400}},
	{name: "lock file the owner cannot read", tool: "claude",
		files: map[string]string{".claude/rules/x.md": "Rule x\n", ".agnostic-ai/" + projectLockName: ""},
		modes: map[string]fs.FileMode{".agnostic-ai/" + projectLockName: 0o200}},
	{name: "skills folder", tool: "claude",
		files: map[string]string{".claude/skills/s/SKILL.md": "---\nname: s\ndescription: d\n---\nBody.\n", ".agnostic-ai/skills/keep/SKILL.md": "---\nname: keep\ndescription: d\n---\nKeep.\n"},
		modes: map[string]fs.FileMode{".agnostic-ai/skills": 0o500}},
	{name: "overlays folder", tool: "codex",
		files: map[string]string{".codex/config.toml": "model = \"o3\"\n", ".agnostic-ai/overlays/keep.toml": "k\n"},
		modes: map[string]fs.FileMode{".agnostic-ai/overlays": 0o500}},
	{name: "spec file the import replaces", tool: "claude",
		files: map[string]string{".claude/rules/keep.md": "New.\n", ".agnostic-ai/rules/keep.md": "Old.\n"},
		modes: map[string]fs.FileMode{".agnostic-ai/rules/keep.md": 0o400}},
	{name: "instructions file the import writes", tool: "claude",
		files: map[string]string{".claude/rules/x.md": "Rule x\n", ".agnostic-ai/AGNOSTIC_AI.md": "# Old\n", "CLAUDE.md": "# New\n"},
		modes: map[string]fs.FileMode{".agnostic-ai/AGNOSTIC_AI.md": 0o400}},
	{name: "project folder", tool: "claude",
		files: map[string]string{".claude/rules/x.md": "Rule x\n"},
		modes: map[string]fs.FileMode{".": 0o500}},
	{name: "gitignore", tool: "claude",
		files: map[string]string{".claude/rules/x.md": "Rule x\n", ".gitignore": "x\n"},
		modes: map[string]fs.FileMode{".gitignore": 0o400}},
	{name: "config file", tool: "claude",
		files: map[string]string{".claude/rules/x.md": "Rule x\n"},
		modes: map[string]fs.FileMode{config.ConfigFileName: 0o400}},
	{name: "tool folder the sync writes", tool: "claude",
		files: map[string]string{".claude/rules/x.md": "Rule x\n"},
		modes: map[string]fs.FileMode{".claude/rules": 0o500, ".claude": 0o500}},
}

var tempSuffix = regexp.MustCompile(`\.[0-9]+\.tmp`)

// buildReadOnlyLayout writes a layout under root and makes its paths
// read-only, opening them up again when the test ends.
func buildReadOnlyLayout(t *testing.T, root string, files map[string]string, modes map[string]fs.FileMode) {
	t.Helper()
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
	writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
	for rel, body := range files {
		writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), body)
	}
	paths := make([]string, 0, len(modes))
	for rel := range modes {
		paths = append(paths, rel)
	}
	sort.Slice(paths, func(i, j int) bool { return strings.Count(paths[i], "/") > strings.Count(paths[j], "/") })
	for _, rel := range paths {
		at := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.Chmod(at, modes[rel]); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(at, 0o700) })
	}
}

func TestImportPreview_EndsAsTheImportOnAPathItCannotWrite(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only folder")
	}
	for _, tc := range readOnlyLayouts {
		t.Run(tc.name, func(t *testing.T) {
			_, _ = previewAndImport(t, func(t *testing.T, root, _ string) {
				t.Helper()
				buildReadOnlyLayout(t, root, tc.files, tc.modes)
			}, tc.tool)
		})
	}
}

func TestUseDryRun_EndsAsTheRealRunOnAPathItCannotWrite(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only folder")
	}
	for _, tc := range readOnlyLayouts {
		t.Run(tc.name, func(t *testing.T) {
			var errs [2]error
			var outs [2]string
			for i, args := range [][]string{{"use", tc.tool, "--dry-run"}, {"use", tc.tool}} {
				root, _ := useDryRunProject(t)
				silence(t)
				isolateGit(t)
				gitInit(t, root)
				buildReadOnlyLayout(t, root, tc.files, tc.modes)
				outs[i], errs[i] = useOutput(t, args...)
				if errs[i] != nil {
					// The dry run leaves out what the real run undoes on the way out.
					if note, ok := errors.AsType[*useRollbackNote](errs[i]); ok {
						errs[i] = note.err
					}
					// A temp file's name ends in a random number.
					errs[i] = errors.New(tempSuffix.ReplaceAllString(rootless(errs[i].Error(), root, root), ".tmp"))
				}
			}
			if (errs[0] == nil) != (errs[1] == nil) || (errs[0] != nil && errs[0].Error() != errs[1].Error()) {
				t.Errorf("the dry run ends with %v, the real run with %v\n%s", errs[0], errs[1], outs[0])
			}
		})
	}
}

// A missing source folder below a read-only folder the project links to
// cannot be created, and the preview names the project's folder.
func TestImportPreview_EndsAsTheImportOnAMissingSourceInAReadOnlyLinkedFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only folder")
	}
	for _, missing := range []string{"missing", "missing/deep"} {
		t.Run(missing, func(t *testing.T) { missingSourceInAReadOnlyLinkedFolder(t, missing) })
	}
}

func missingSourceInAReadOnlyLinkedFolder(t *testing.T, missing string) {
	t.Helper()
	_, _ = previewAndImport(t, func(t *testing.T, root, outside string) {
		t.Helper()
		writeFile(t, filepath.Join(outside, "keep.md"), "Keep.\n")
		// The config names the folder through a link, so the message
		// keeps the config's spelling, not the resolved one. The name
		// starts with outside's, which rootless replaces in both runs.
		spelled := outside + "-spelled"
		if err := os.Symlink(outside, spelled); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\nsources:\n  rules: "+filepath.Join(spelled, filepath.FromSlash(missing))+"\n")
		writeFile(t, filepath.Join(root, ".claude/rules/x.md"), "Rule x\n")
		if err := os.Symlink(outside, filepath.Join(root, "docs")); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(outside, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(outside, 0o700) })
	}, "claude")
}

// `init --from` takes the project lock before it scaffolds, so its
// preview stops where the real run does in a project it cannot write.
func TestInitFromDryRun_EndsAsTheRealRunInAReadOnlyProject(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only folder")
	}
	captureLogOut(t)
	var errs [2]error
	for i, args := range [][]string{{"--from", "claude", "--all", "--dry-run"}, {"--from", "claude", "--all"}} {
		root := t.TempDir()
		testutil.Chdir(t, root)
		writeFile(t, ".claude/rules/x.md", "Rule x\n")
		if err := os.Chmod(root, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(root, 0o700) })
		_, errs[i] = runInitCapturingStdout(t, args...)
	}
	if errs[0] == nil || errs[1] == nil || errs[0].Error() != errs[1].Error() {
		t.Fatalf("the dry run ends with %v, the real run with %v", errs[0], errs[1])
	}
}

// A folder the copy locks keeps that lock when the project's modes apply.
func TestPreviewModes_KeepALockedFolderLocked(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "rules")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	modes := &previewModes{}
	modes.keepDir(dir, 0o555)
	modes.lock(dir, 0o111)
	if err := modes.apply(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o111 {
		t.Fatalf("mode = %v, want the locked 0111", got)
	}
}

// The plan reads each generated file, the real sync only writes it: a
// generated file or folder the user cannot read or write ends the dry run
// as it ends the real run (#4657).
func TestUseDryRun_EndsAsTheRealRunOnAGeneratedPathItCannotUse(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads and writes every file")
	}
	for _, tc := range []struct {
		name, path string
		mode       fs.FileMode
	}{
		{name: "file the user cannot read", path: "CLAUDE.md", mode: 0o200},
		{name: "file the user cannot read or write", path: "CLAUDE.md", mode: 0o000},
		{name: "rules folder the user cannot write", path: ".claude/rules", mode: 0o500},
		{name: "rules folder the user cannot open", path: ".claude/rules", mode: 0o000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var errs [2]error
			var outs [2]string
			for i, args := range [][]string{{"use", "codex", "--dry-run"}, {"use", "codex"}} {
				root, _ := useDryRunProject(t)
				silence(t)
				isolateGit(t)
				gitInit(t, root)
				writeFile(t, config.ConfigFileName, "version: 1\ntargets: [claude]\n")
				writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n")
				writeFile(t, ".agnostic-ai/rules/x.md", "---\ndescription: x\n---\nDo x.\n")
				if out, err := useOutput(t, "sync"); err != nil {
					t.Fatalf("sync: %v\n%s", err, out)
				}
				writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nEdited.\n")
				writeFile(t, ".agnostic-ai/rules/x.md", "---\ndescription: x\n---\nDo x, edited.\n")
				at := filepath.Join(root, filepath.FromSlash(tc.path))
				if _, err := os.Lstat(at); err != nil {
					t.Skipf("the sync wrote no %s: %v", tc.path, err)
				}
				if err := os.Chmod(at, tc.mode); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(at, 0o700) })
				outs[i], errs[i] = useOutput(t, args...)
				if errs[i] != nil {
					if note, ok := errors.AsType[*useRollbackNote](errs[i]); ok {
						errs[i] = note.err
					}
					errs[i] = errors.New(tempSuffix.ReplaceAllString(rootless(errs[i].Error(), root, root), ".tmp"))
				}
			}
			if (errs[0] == nil) != (errs[1] == nil) || (errs[0] != nil && errs[0].Error() != errs[1].Error()) {
				t.Errorf("the dry run ends with %v, the real run with %v\n%s", errs[0], errs[1], outs[0])
			}
		})
	}
}
