//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/testutil/importtest"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func makeSpecialFile(t *testing.T, path, kind string) {
	t.Helper()
	importtest.MakeSpecialFile(t, path, kind)
}

func releasePipesAfter(d time.Duration, roots ...string) func() bool {
	return importtest.ReleasePipesAfter(d, roots...)
}

// A pipe, a socket or a device has no bytes to copy: opening a pipe
// waits for a writer, a socket cannot be opened. A real import that
// reads no such entry ends at once, so its preview must too, with the
// same plan. Each preview runs under a deadline that releases a reader
// blocked on a pipe, so a regression fails instead of hanging.
func TestImportPreview_DoesNotOpenAPipeOrSocketTheImportDoesNotRead(t *testing.T) {
	const ignore = "private/\nfifo-dir/\n"
	cases := []struct {
		name, source string
		// special is the path, project-relative or below the outside
		// folder when it starts with "out/", of the pipe or socket.
		special string
		// links maps a link to its target, both read like special.
		links map[string]string
		// stops is set when the import and the preview both stop.
		stops bool
	}{
		{name: "link behind a folder link out of the project", source: "codex",
			special: "out/p", links: map[string]string{"sub": "out", "out/pl": "p"}},
		{name: "link behind a folder link to an ignored folder", source: "codex",
			special: "fifo-dir/p", links: map[string]string{"sub": "private", "private/pl": "../fifo-dir/p"}},
		{name: "link at the root to an ignored folder", source: "codex",
			special: "fifo-dir/p", links: map[string]string{"pl": "fifo-dir/p"}},
		{name: "link at the root to an ignored folder, claude", source: "claude",
			special: "fifo-dir/p", links: map[string]string{"pl": "fifo-dir/p"}},
		{name: "instructions file an importer opens by name, linked to an ignored folder", source: "claude",
			special: "fifo-dir/p", links: map[string]string{"CLAUDE.md": "fifo-dir/p"}, stops: true},
		{name: "instructions file an importer opens by name, linked out of the project", source: "codex",
			special: "out/p", links: map[string]string{"AGENTS.md": "out/p"}, stops: true},
		{name: "file the import writes, linked to an ignored folder", source: "claude",
			special: "fifo-dir/p", links: map[string]string{".agnostic-ai/AGNOSTIC_AI.md": "../fifo-dir/p"}, stops: true},
		{name: "rule in a tool folder, linked to an ignored folder", source: "claude",
			special: "fifo-dir/p", links: map[string]string{".claude/rules/pl.md": "../../fifo-dir/p"}, stops: true},
	}
	for _, kind := range []string{"pipe", "socket"} {
		for _, tc := range cases {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				var roots []string
				place := func(root, outside, p string) string {
					if rest, ok := cutOut(p); ok {
						return filepath.Join(outside, rest)
					}
					return filepath.Join(root, p)
				}
				build := func(t *testing.T, root, outside string) {
					t.Helper()
					roots = append(roots, root, outside)
					writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n")
					writeFile(t, filepath.Join(root, ".gitignore"), ignore)
					if tc.links["AGENTS.md"] == "" {
						writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
					}
					writeFile(t, filepath.Join(root, "private", "keep.txt"), "kept\n")
					if err := os.MkdirAll(outside, 0o755); err != nil {
						t.Fatal(err)
					}
					makeSpecialFile(t, place(root, outside, tc.special), kind)
					for link, target := range tc.links {
						at := place(root, outside, link)
						if rest, ok := cutOut(target); ok {
							rel, err := filepath.Rel(filepath.Dir(at), filepath.Join(outside, rest))
							if err != nil {
								t.Fatal(err)
							}
							target = rel
						}
						if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
							t.Fatal(err)
						}
						testutil.SymlinkOrSkip(t, target, at)
					}
				}
				var stop func() bool
				_, err := previewAndImport(t, func(t *testing.T, root, outside string) {
					t.Helper()
					build(t, root, outside)
					if len(roots) == 4 {
						stop = releasePipesAfter(5*time.Second, roots...)
						t.Cleanup(func() { stop() })
					}
				}, tc.source)
				if stop != nil && stop() {
					t.Fatal("the preview or the import waited on a pipe")
				}
				if (err != nil) != tc.stops {
					t.Fatalf("the preview ends with %v, want stop=%v", err, tc.stops)
				}
				// The import refuses the link before it opens anything.
				if err != nil && !strings.HasPrefix(err.Error(), "refusing to read ") {
					t.Fatalf("the preview ends with %v, want the refusal of the import", err)
				}
			})
		}
	}
}

// cutOut returns p below the outside folder when p starts with "out".
func cutOut(p string) (string, bool) {
	if p == "out" {
		return ".", true
	}
	return strings.CutPrefix(p, "out/")
}
