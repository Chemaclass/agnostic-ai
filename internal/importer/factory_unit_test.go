package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportFactoryHooks_NamesAreStableAcrossRuns(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, ".factory", "hooks.json"), factoryRegexHooks)
	var runs [2][]string
	for i := range runs {
		dst := filepath.Join(dir, "out", string(rune('a'+i)))
		if err := os.MkdirAll(dst, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := importFactoryHooks(dir, dst); err != nil {
			t.Fatal(err)
		}
		runs[i] = readDirNames(t, dst)
	}
	if len(runs[0]) != 1 || strings.Join(runs[0], ",") != strings.Join(runs[1], ",") {
		t.Errorf("spec names differ between runs: %v and %v", runs[0], runs[1])
	}
}
