package cli

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestFilterTargets_ATargetNamedTwiceRunsOnce(t *testing.T) {
	got, err := filterTargets([]string{"claude", "cursor"}, []string{"cursor", "claude", "cursor"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"cursor", "claude"}; !slices.Equal(got, want) {
		t.Errorf("filterTargets = %v, want %v", got, want)
	}
	got, err = filterTargets([]string{"claude", "claude", "cursor"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"claude", "cursor"}; !slices.Equal(got, want) {
		t.Errorf("filterTargets = %v, want %v", got, want)
	}
}

func TestRender_ATargetNamedTwiceRendersOnce(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "style.md"), "---\nname: style\n---\nUse tabs.\n")
	once, err := runCLI(t, "render", ".agnostic-ai/rules/style.md", "-t", "claude")
	if err != nil {
		t.Fatalf("render: %v\n%s", err, once)
	}
	twice, err := runCLI(t, "render", ".agnostic-ai/rules/style.md", "-t", "claude,claude")
	if err != nil {
		t.Fatalf("render: %v\n%s", err, twice)
	}
	if once != twice {
		t.Errorf("a repeated target changed the output:\n--- once\n%s\n--- twice\n%s", once, twice)
	}
}
