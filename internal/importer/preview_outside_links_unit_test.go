package importer

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// The guard keeps an overlay as it was to put it back after the run. One
// that is a link leading outside the project is refused, not read.
func TestLocalImportGuardSave_RefusesAnOverlayLinkedOutOfTheProject(t *testing.T) {
	root, secret := instructionsProject(t)
	overlay := codexOverlayPath(root)
	if err := os.MkdirAll(filepath.Dir(overlay), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, secret, overlay)
	g := &localImportGuard{overlays: map[string]spec.Kind{overlay: spec.KindSettings}}

	saved := map[string]*savedImportFile{}
	var dirs []string
	err := g.save(overlay, saved, &dirs)
	if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok {
		t.Fatalf("want a link refusal, got %v", err)
	}
	if prior := saved[overlay]; prior != nil && strings.Contains(string(prior.data), linkedMarker) {
		t.Errorf("the guard read the linked text: %q", prior.data)
	}
}
