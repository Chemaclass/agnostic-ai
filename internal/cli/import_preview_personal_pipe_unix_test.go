//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// A personal file linked to a pipe in an ignored folder stands in the
// copy as a link to nothing. The read of it refuses the pipe in the
// import's words, without waiting on it (#4806). Unix only: Windows has
// no named pipe in a folder.
func TestImportPreview_EndsAsTheImportOnAPersonalFileLinkedToAnIgnoredPipe(t *testing.T) {
	for name, link := range map[string]struct{ at, to, want string }{
		"personal spec":   {at: ".agnostic-ai/local/rules/foo.md", to: "../../../ignored/x.md", want: "pipe or a device"},
		"personal config": {at: config.LocalOverrideFileName, to: "ignored/x.md", want: "pipe or a device"},
		"personal config linked to the null device": {at: config.LocalOverrideFileName, to: os.DevNull, want: "refusing to read"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := previewAndFailedImport(t, func(t *testing.T, root, _ string) {
				t.Helper()
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
				// The real run lists the personal config in .gitignore before
				// it loads, yet then reads Git's earlier answer for it, so it
				// is listed here from the start (#4839).
				writeFile(t, filepath.Join(root, ".gitignore"), "ignored/\n/"+config.LocalOverrideFileName+"\n")
				writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "Native rule.\n")
				fifoAt(t, filepath.Join(root, "ignored", "x.md"))
				at := filepath.Join(root, filepath.FromSlash(link.at))
				if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(link.to, at); err != nil {
					t.Fatal(err)
				}
			}, "claude")
			if err == nil || !strings.Contains(err.Error(), link.want) {
				t.Fatalf("the preview ends with %v, want %q", err, link.want)
			}
		})
	}
}
