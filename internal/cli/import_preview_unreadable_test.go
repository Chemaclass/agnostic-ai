//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A file or folder the user cannot read is no reason for the preview to
// stop when the real import never reads it. Where an importer does read
// it, the preview stops as the import does, with the same message.
func TestImportPreview_EndsAsTheImportOnAnUnreadableFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file of mode 000")
	}
	const ignore = "private/\n"
	cases := []struct {
		name, source string
		// locked is the path, project-relative or below the outside
		// folder when it starts with "out/", made unreadable; a trailing
		// slash makes it a folder.
		locked string
		links  map[string]string
		// stops holds the start of the message both end with, or "".
		stops string
	}{
		{name: "file no importer reads", source: "codex", locked: "pkg/secret.txt"},
		{name: "file behind a folder link out of the project", source: "codex",
			locked: "out/notes/secret.txt", links: map[string]string{"sub": "out"}},
		{name: "file behind a folder link to an ignored folder", source: "codex",
			locked: "private/secret.txt", links: map[string]string{"sub": "private"}},
		{name: "link at the root to an unreadable ignored file", source: "codex",
			locked: "private/secret.txt", links: map[string]string{"sl": "private/secret.txt"}},
		{name: "spec rule no importer reads", source: "codex", locked: ".agnostic-ai/rules/x.md"},
		{name: "folder no importer walks, behind a folder link out of the project", source: "codex",
			locked: "out/locked/", links: map[string]string{"sub": "out"}},
		{name: "instructions file an importer reads", source: "codex", locked: "AGENTS.md",
			stops: "read AGENTS.md: open AGENTS.md: permission denied"},
		{name: "nested instructions file an importer reads", source: "codex", locked: "pkg/AGENTS.md",
			stops: "read pkg/AGENTS.md: open pkg/AGENTS.md: permission denied"},
		{name: "rule in a tool folder", source: "claude", locked: ".claude/rules/p.md",
			stops: "read .claude/rules/p.md: open .claude/rules/p.md: permission denied"},
		{name: "folder the nested search walks", source: "codex", locked: "pkg/locked/",
			stops: "open pkg/locked: permission denied"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := previewAndImport(t, func(t *testing.T, root, outside string) {
				t.Helper()
				place := func(p string) string {
					if rest, ok := cutOut(p); ok {
						return filepath.Join(outside, rest)
					}
					return filepath.Join(root, p)
				}
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n")
				writeFile(t, filepath.Join(root, ".gitignore"), ignore)
				if tc.locked != "AGENTS.md" {
					writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
				}
				writeFile(t, filepath.Join(root, "private", "keep.txt"), "kept\n")
				at := place(strings.TrimSuffix(tc.locked, "/"))
				if strings.HasSuffix(tc.locked, "/") {
					writeFile(t, filepath.Join(at, "AGENTS.md"), "Locked notes "+linkedMarker+"\n")
				} else {
					writeFile(t, at, "Locked text "+linkedMarker+"\n")
				}
				for link, target := range tc.links {
					from := place(link)
					if rest, ok := cutOut(target); ok {
						target = relativeTo(t, from, filepath.Join(outside, rest))
					}
					if err := os.MkdirAll(filepath.Dir(from), 0o755); err != nil {
						t.Fatal(err)
					}
					testutil.SymlinkOrSkip(t, target, from)
				}
				if err := os.Chmod(at, 0); err != nil {
					t.Fatal(err)
				}
				// Registered after the temp folders, so it runs before their removal.
				t.Cleanup(func() { _ = os.Chmod(at, 0o700) })
			}, tc.source)
			if tc.stops == "" {
				if err != nil {
					t.Fatalf("the preview stops: %v", err)
				}
				return
			}
			if err == nil || err.Error() != tc.stops {
				t.Fatalf("the preview ends with %v, want %q as the import", err, tc.stops)
			}
		})
	}
}
