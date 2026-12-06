package cli

import (
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// The import lists the personal config in .gitignore before it loads the
// config, so a link to an ignored file there reads as ignored too, in the
// import as in its preview (#4839).
func TestImport_ReadsAPersonalConfigLinkItHasJustIgnored(t *testing.T) {
	for name, ignores := range map[string]string{
		"not listed yet": "ignored/\n",
		"listed already": "ignored/\n/" + config.LocalOverrideFileName + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := previewAndImport(t, func(t *testing.T, root, _ string) {
				t.Helper()
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
				writeFile(t, filepath.Join(root, ".gitignore"), ignores)
				writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "Native rule.\n")
				writeFile(t, filepath.Join(root, "ignored", "x.yaml"), "version: 1\n")
				link := filepath.Join(root, config.LocalOverrideFileName)
				testutil.SymlinkOrSkip(t, relativeTo(t, link, filepath.Join(root, "ignored", "x.yaml")), link)
			}, "claude")
			if err != nil {
				t.Fatalf("the import ends with %v, want it to read the personal config", err)
			}
		})
	}
}
