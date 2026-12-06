package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// The import loads the personal config before it lists it in
// .gitignore, so a link to an ignored file that .gitignore does not list
// yet is refused, in the import as in its preview, and one it lists
// already is read (#4839).
func TestImport_EndsAsItsPreviewOnAPersonalConfigLinkedToAnIgnoredFile(t *testing.T) {
	for name, c := range map[string]struct{ ignores, refusal string }{
		"not listed yet": {ignores: "ignored/\n", refusal: "which Git ignores and may hold secrets"},
		"listed already": {ignores: "ignored/\n/" + config.LocalOverrideFileName + "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := previewAndImport(t, func(t *testing.T, root, _ string) {
				t.Helper()
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
				writeFile(t, filepath.Join(root, ".gitignore"), c.ignores)
				writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "Native rule.\n")
				writeFile(t, filepath.Join(root, "ignored", "x.yaml"), "version: 1\n")
				link := filepath.Join(root, config.LocalOverrideFileName)
				testutil.SymlinkOrSkip(t, relativeTo(t, link, filepath.Join(root, "ignored", "x.yaml")), link)
			}, "claude")
			if c.refusal == "" && err != nil {
				t.Fatalf("the import ends with %v, want it to read the personal config", err)
			}
			if c.refusal != "" && (err == nil || !strings.Contains(err.Error(), c.refusal)) {
				t.Fatalf("the import ends with %v, want the refusal of the link", err)
			}
		})
	}
}
