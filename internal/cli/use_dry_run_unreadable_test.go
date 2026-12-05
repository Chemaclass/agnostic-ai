//go:build !windows

package cli

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A file or folder the user cannot read stops `use --dry-run` only where
// `use` reads it, and then with the same message (#4635).
func TestUseDryRun_EndsAsTheRealRunOnAnUnreadableFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file of mode 000")
	}
	cases := []struct {
		name, tool string
		// locked is the path, project-relative or below the outside
		// folder when it starts with "out/", made unreadable; a trailing
		// slash makes it a folder.
		locked string
		// mode is the mode locked gets, 000 when unset.
		mode fs.FileMode
		// files replace the file written at or in locked.
		files map[string]string
		links map[string]string
		stops bool
	}{
		{name: "file no importer reads", tool: "codex", locked: "pkg/secret.txt"},
		{name: "file in a tool folder no importer reads", tool: "codex", locked: ".codex/notes.txt"},
		{name: "file behind a folder link out of the project", tool: "codex",
			locked: "out/notes/secret.txt", links: map[string]string{"sub": "out"}},
		{name: "file behind a folder link to an ignored folder", tool: "codex",
			locked: "private/secret.txt", links: map[string]string{"sub": "private"}},
		{name: "folder behind a folder link out of the project", tool: "codex",
			locked: "out/locked/", links: map[string]string{"sub": "out"}},
		{name: "instructions file an importer reads", tool: "codex", locked: "AGENTS.md", stops: true},
		{name: "nested instructions file an importer reads", tool: "codex", locked: "pkg/AGENTS.md", stops: true},
		{name: "spec rule the sync reads", tool: "codex", locked: ".agnostic-ai/rules/x.md", stops: true},
		{name: "folder the nested search walks", tool: "codex", locked: "pkg/locked/", stops: true},
		{name: "link in a folder that lists but does not open", tool: "codex", locked: "pkg/locked/", mode: 0o600,
			files: map[string]string{"pkg/x.txt": "x\n"}, links: map[string]string{"pkg/locked/link": "../x.txt"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, _ := useDryRunProject(t)
			silence(t)
			isolateGit(t)
			gitInit(t, root)
			outside := t.TempDir()
			place := func(p string) string {
				if rest, ok := cutOut(p); ok {
					return filepath.Join(outside, rest)
				}
				return filepath.Join(root, p)
			}
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
			writeFile(t, filepath.Join(root, ".gitignore"), "private/\n")
			if tc.locked != "AGENTS.md" {
				writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
			}
			writeFile(t, filepath.Join(root, "private", "keep.txt"), "kept\n")
			at := place(strings.TrimSuffix(tc.locked, "/"))
			for p, text := range tc.files {
				writeFile(t, place(p), text)
			}
			switch {
			case tc.files != nil:
				if err := os.MkdirAll(at, 0o755); err != nil {
					t.Fatal(err)
				}
			case strings.HasSuffix(tc.locked, "/"):
				writeFile(t, filepath.Join(at, "AGENTS.md"), "Locked notes "+linkedMarker+"\n")
			default:
				writeFile(t, at, "Locked text "+linkedMarker+"\n")
			}
			for link, target := range tc.links {
				from := place(link)
				if rest, ok := cutOut(target); ok {
					target = relativeTo(t, from, filepath.Join(outside, rest))
				}
				testutil.SymlinkOrSkip(t, target, from)
			}
			if err := os.Chmod(at, tc.mode); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(at, 0o700) })

			before := useSnapshot(t, root)
			out, err := useOutput(t, "use", tc.tool, "--dry-run")
			if after := useSnapshot(t, root); !maps.Equal(before, after) {
				t.Fatalf("the dry run changed the project")
			}
			if strings.Contains(out, linkedMarker) || (err != nil && strings.Contains(err.Error(), linkedMarker)) {
				t.Errorf("the dry run prints the unreadable file's text:\n%s\n%v", out, err)
			}
			planned := slices.DeleteFunc(plannedPaths(out), filepath.IsAbs)
			realOut, realErr := useOutput(t, "use", tc.tool)
			changed := useRunChanges(before, useSnapshot(t, root))
			if (err != nil) != tc.stops || (realErr != nil) != tc.stops {
				t.Fatalf("the dry run ends with %v, the real run with %v, want stopping %v\n%s\n%s", err, realErr, tc.stops, out, realOut)
			}
			if tc.stops {
				// The dry run leaves out what the real run undoes on the way out.
				if note, ok := errors.AsType[*useRollbackNote](realErr); ok {
					realErr = note.err
				}
				if err.Error() != realErr.Error() {
					t.Errorf("the dry run ends with %q, the real run with %q", err, realErr)
				}
				return
			}
			if !slices.Equal(planned, changed) {
				t.Errorf("the dry run planned\n  %s\nthe real run changed\n  %s\ndry run output:\n%s",
					strings.Join(planned, "\n  "), strings.Join(changed, "\n  "), out)
			}
		})
	}
}

// A file the run writes and then cannot read still shows as changed.
func TestSnapshotPreviewTree_SeesAChangeToAFileItCannotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file of mode 000")
	}
	root := t.TempDir()
	path := filepath.Join(root, "notes.txt")
	writeFile(t, path, "one\n")
	if err := os.Chmod(path, 0o200); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
	before, err := snapshotPreviewTree(root)
	if err != nil {
		t.Fatalf("snapshot of a file it cannot read: %v", err)
	}
	if err := os.WriteFile(path, []byte("two\n"), 0o200); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	after, err := snapshotPreviewTree(root)
	if err != nil {
		t.Fatalf("snapshot of a file it cannot read: %v", err)
	}
	if got := before.changes(after); !slices.Equal(got, []string{"change notes.txt"}) {
		t.Errorf("changes = %q, want the unreadable file changed", got)
	}
	if got := after.changes(after); len(got) != 0 {
		t.Errorf("an unchanged unreadable file shows as %q", got)
	}
}
