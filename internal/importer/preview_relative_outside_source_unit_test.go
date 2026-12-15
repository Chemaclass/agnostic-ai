package importer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// An older version entered through a link to the project's parent keyed
// the sum under that link's spelling, which neither spelling from the
// real path rebuilds, so it is found by the folder it resolves to (#4743).
func TestSpecSumOf_FindsASumKeyedThroughALinkToTheParent(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(base, "real", "shared", "rules", "foo.md"), "Old\n")
	if err := os.MkdirAll(filepath.Join(base, "real", "proj"), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, "real", filepath.Join(base, "plink"))
	legacy := filepath.ToSlash(filepath.Join(base, "plink", "shared", "rules", "foo.md"))
	decoy := filepath.ToSlash(filepath.Join(base, "plink", "shared", "rules", "bar.md"))
	sums := map[string]ledger.SpecFileSum{legacy: {Sum: "s"}, decoy: {Sum: "d"}}
	enterAs(t, filepath.Join(base, "real", "proj"))

	rec, old, ok := specSumOf(sums, "../shared/rules/foo.md")

	if !ok || old != legacy || rec.Sum != "s" {
		t.Errorf("specSumOf = %+v, %q, %v; want the sum under %q", rec, old, ok, legacy)
	}
}
