//go:build !windows

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
)

// Unix resolves ".." from the folder a link leads to, so through a link
// to the project and from its real path, ../shared/rules names one
// folder. Windows takes ".." from the link's spelling, where the two
// name different folders, so these cases cannot happen there.

// A sum recorded through the link is found from the real path, and one an
// older version recorded under the link's spelling is still found, so a
// spec the import wrote is not taken for one it would replace (#4743).
func TestImport_FindsARelativeSourceSumFromEitherSpelling(t *testing.T) {
	for name, record := range map[string]func(t *testing.T, base string){
		"recorded through the link": func(t *testing.T, base string) {
			t.Helper()
			if out, err := runCLI(t, "import", "claude", "--overwrite"); err != nil {
				t.Fatalf("import --overwrite: %v\n%s", err, out)
			}
		},
		"recorded under the link's spelling": func(t *testing.T, base string) {
			t.Helper()
			if out, err := runCLI(t, "import", "claude", "--overwrite"); err != nil {
				t.Fatalf("import --overwrite: %v\n%s", err, out)
			}
			state := readStateFile(".")
			real := filepath.ToSlash(filepath.Join(base, "real", "shared", "rules", "foo.md"))
			rec, ok := state.SpecFileSums[real]
			if !ok {
				t.Fatalf("no sum under %s: %v", real, state.SpecFileSums)
			}
			delete(state.SpecFileSums, real)
			state.SpecFileSums[filepath.ToSlash(filepath.Join(base, "shared", "rules", "foo.md"))] = rec
			data, err := json.Marshal(state)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, ledger.StateFilePath("."), string(data))
		},
	} {
		t.Run(name, func(t *testing.T) {
			base := linkedProject(t, "Old\n")
			record(t, base)
			if got := readFile(t, filepath.Join(base, "real", "shared", "rules", "foo.md")); !strings.Contains(got, "Rule foo") {
				t.Fatalf("the overwrite left %q", got)
			}
			// An import that changes nothing keeps the record, under the
			// key both spellings find.
			if out, err := runCLI(t, "import", "claude"); err != nil {
				t.Fatalf("unchanged import: %v\n%s", err, out)
			}
			real := filepath.ToSlash(filepath.Join(base, "real", "shared", "rules", "foo.md"))
			if _, ok := readStateFile(".").SpecFileSums[real]; !ok {
				t.Fatalf("no sum under %s after an unchanged import: %v", real, readStateFile(".").SpecFileSums)
			}
			for _, dir := range []string{filepath.Join(base, "link"), filepath.Join(base, "real", "proj")} {
				enterAs(t, dir)
				writeFile(t, ".claude/rules/foo.md", "Rule foo, edited in "+filepath.Base(dir)+"\n")
				if out, err := runCLI(t, "import", "claude"); err != nil {
					t.Errorf("import from %s: %v\n%s", dir, err, out)
				}
			}
		})
	}
}

// A sync through the link sums the spec the system reads, so the import
// that follows takes it for what the sync wrote, from either spelling.
func TestImport_KeepsASyncedRelativeSourceSpecWhenEnteredThroughALink(t *testing.T) {
	base := linkedProject(t, "Old\n")
	writeFile(t, config.ConfigFileName, "version: 1\ntargets: [claude, gemini]\nsources:\n  rules: ../shared/rules\n")
	allowInUserConfig(t, filepath.Join(base, "real", "shared"), filepath.Join(base, "shared"))
	if err := os.Remove(".claude/rules/foo.md"); err != nil {
		t.Fatal(err)
	}
	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	for _, dir := range []string{filepath.Join(base, "link"), filepath.Join(base, "real", "proj")} {
		enterAs(t, dir)
		writeFile(t, ".claude/rules/foo.md", "Rule foo\n")
		if out, err := runCLI(t, "import", "claude", "--dry-run"); err != nil {
			t.Errorf("import --dry-run from %s: %v\n%s", dir, err, out)
		}
	}
	enterAs(t, filepath.Join(base, "link"))
	if out, err := runCLI(t, "import", "claude"); err != nil {
		t.Errorf("import from the link: %v\n%s", err, out)
	}
}
