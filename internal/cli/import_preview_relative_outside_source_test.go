package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A relative source folder outside the project, such as ../shared/rules,
// is where the import writes its specs; the preview plans the same and
// leaves that folder unchanged (#4667).
func TestImportPreview_EndsAsTheImportOnARelativeSourceOutsideTheProject(t *testing.T) {
	for _, tc := range []struct {
		name string
		// existing are files written in the outside folder first.
		existing map[string]string
		missing  bool
	}{
		{name: "empty source folder"},
		{name: "missing source folder", missing: true},
		{name: "spec the import keeps", existing: map[string]string{"rules/keep.md": "Keep.\n"}},
		{name: "spec the import would replace", existing: map[string]string{"rules/foo.md": "Old.\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var previewOutside string
			var before map[string]string
			_, _ = previewAndImport(t, func(t *testing.T, root, outside string) {
				t.Helper()
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\nsources:\n  rules: ../outside/rules\n")
				writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
				writeFile(t, filepath.Join(root, ".claude/rules/foo.md"), "Rule foo\n")
				if !tc.missing {
					if err := os.MkdirAll(filepath.Join(outside, "rules"), 0o755); err != nil {
						t.Fatal(err)
					}
				}
				for rel, body := range tc.existing {
					writeFile(t, filepath.Join(outside, filepath.FromSlash(rel)), body)
				}
				if previewOutside == "" {
					previewOutside, before = outside, outsideFiles(t, outside)
				}
			}, "claude")
			if after := outsideFiles(t, previewOutside); !sameFiles(before, after) {
				t.Fatalf("the preview changed the source folder outside:\n%v\n%v", before, after)
			}
		})
	}
}

func TestUseDryRun_EndsAsTheRealRunOnARelativeSourceOutsideTheProject(t *testing.T) {
	var errs [2]error
	var outs [2]string
	for i, args := range [][]string{{"use", "claude", "--dry-run"}, {"use", "claude"}} {
		useDryRunProject(t)
		silence(t)
		isolateGit(t)
		root := filepath.Join(t.TempDir(), "project")
		gitInit(t, root)
		testutil.Chdir(t, root)
		writeFile(t, config.ConfigFileName, "version: 1\ntargets: [gemini]\nsources:\n  rules: ../shared/rules\n")
		writeFile(t, "AGENTS.md", "# Notes\n")
		writeFile(t, ".claude/rules/foo.md", "Rule foo\n")
		outs[i], errs[i] = useOutput(t, args...)
	}
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("the dry run ends with %v, the real run with %v\n%s", errs[0], errs[1], outs[0])
	}
}

// outsideFiles reads the files below dir, or nothing when it is missing.
func outsideFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return map[string]string{}
	}
	return projectFiles(t, dir)
}
