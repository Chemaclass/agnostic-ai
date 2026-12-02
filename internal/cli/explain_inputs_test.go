package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// explain --inputs lists what a hook must watch: the config, the source
// tree, .gitignore, a source directory outside .agnostic-ai/, and each
// file a review inlines with @path, but not an @path inside a code fence.
func TestExplainInputs_ListsConfigSourcesAndReviewIncludes(t *testing.T) {
	dir := setupFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"), []byte("version: 1\ntargets: [cursor]\nsources:\n  rules: docs/rules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "apps", "web", "README.md"), "Web notes.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "reviews", "web.md"), "---\nname: web\n---\n@apps/web/README.md\n\n```\n@not/this.md\n```\n")
	testutil.Chdir(t, dir)
	silence(t)

	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"explain", "--inputs"})
	if err := root.Execute(); err != nil {
		t.Fatalf("explain --inputs: %v", err)
	}
	want := ".agnostic-ai/**\n.gitignore\nagnostic-ai.local.yaml\nagnostic-ai.yaml\napps/web/README.md\ndocs/rules/**\n"
	if got := out.String(); got != want {
		t.Errorf("explain --inputs:\n%s\nwant:\n%s", got, want)
	}
	if strings.Contains(out.String(), "not/this.md") {
		t.Error("an @path inside a code fence is not an input")
	}
}

func TestExplainInputs_ListsOnlyReviewBodyIncludes(t *testing.T) {
	const review = "---\nname: web\ndescription: |\n  @metadata-only.md\n---\n@actual.md\n"
	for _, tc := range []struct {
		name string
		text string
	}{
		{"byte order mark", "\U0000FEFF" + review},
		{"leading blank line", "\n" + review},
		{"CRLF and leading blank line", "\r\n" + strings.ReplaceAll(review, "\n", "\r\n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.TempCwd(t)
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [cursor]\n")
			writeFile(t, "actual.md", "Project notes.\n")
			writeFile(t, ".agnostic-ai/reviews/web.md", tc.text)

			out, err := runCLI(t, "explain", "--inputs")
			if err != nil {
				t.Fatal(err)
			}
			inputs := strings.Split(out, "\n")
			if !slices.Contains(inputs, "actual.md") || slices.Contains(inputs, "metadata-only.md") {
				t.Errorf("expected only the body include among the inputs, got:\n%s", out)
			}
		})
	}
}
