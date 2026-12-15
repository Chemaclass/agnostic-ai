package importer

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

// Every overlay an importer writes must be one sync reads, or the warning
// would flag a file `import` just created.
func TestUnreadOverlays_ImportedOverlaysAreKnown(t *testing.T) {
	root := "."
	paths := []string{
		ClaudeOverlayPath(root),
		codexOverlayPath(root),
		codexExecPoliciesOverlayPath(root),
		codexExecPoliciesHeaderOverlayPath(root),
		filepath.Join(root, config.AgnosticOverlayDir, claudeHookOrderFile),
	}
	for tool, helpers := range helperFilesByTool {
		for _, h := range helpers {
			paths = append(paths, helperOverlayPath(root, tool, h.basename))
		}
	}
	for _, p := range paths {
		rel, err := filepath.Rel(config.AgnosticOverlayDir, p)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(adapters.KnownOverlays(), func(overlay adapters.KnownOverlay) bool {
			return overlay.Covers(filepath.ToSlash(rel))
		}) {
			t.Errorf("%s is written by import but no target reads it", p)
		}
	}
}
