package spec

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// A review's `@path` lines inline their file each time, so the cap is on
// the bytes all of them pull in.
func TestResolveIncludes_RefusesIncludesOverTheCapInTotal(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "b.md"), []byte(strings.Repeat("a", 200_000)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("@b.md\n", 60)
	_, err := resolveIncludes(body, root)
	if err == nil || !strings.Contains(err.Error(), "8388608") || !strings.Contains(err.Error(), "b.md") {
		t.Fatalf("want a refusal naming the line and the limit, got %v", err)
	}
	if out, err := resolveIncludes(strings.Repeat("@b.md\n", 20), root); err != nil || len(out) < 20*200_000 {
		t.Fatalf("4 MB of includes must resolve, got %d bytes, %v", len(out), err)
	}
	if config.MaxFileBytes != 8<<20 {
		t.Fatal("the test assumes the 8 MiB limit")
	}
}

// The review specs of one layer share one budget: each of them including
// one large file would otherwise hold it once per spec.
func TestResolveEntryIncludes_OneBudgetForAllTheReviewSpecs(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "b.md"), []byte(strings.Repeat("a", 5_000_000)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var entries []Entry
	for i := range 50 {
		entries = append(entries, Entry{Name: fmt.Sprintf("r%d", i), Path: fmt.Sprintf("r%d.md", i), Body: "@b.md\n"})
	}
	err := resolveEntryIncludes(entries, root, newIncludeBudget())
	if err == nil || !strings.Contains(err.Error(), "8388608") || !strings.Contains(err.Error(), "r1.md") {
		t.Fatalf("want a refusal at the second spec naming the limit, got %v", err)
	}
	entries = entries[:1]
	if err := resolveEntryIncludes(entries, root, newIncludeBudget()); err != nil {
		t.Fatalf("one spec under the limit must resolve: %v", err)
	}
}

// The layers of one load share the budget too: the personal layer can hold
// a tracked file that includes what the project's reviews include.
func TestLoadLayered_ReviewIncludesShareOneBudgetAcrossLayers(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "b.md"), []byte(strings.Repeat("a", 5_000_000)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var layers []Layer
	for _, name := range []string{"project", "local"} {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "r.md"), []byte("---\nname: "+name+"\ndescription: d\n---\n@b.md\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		layers = append(layers, Layer{Name: name, Root: root, IncludeRoot: root, Sources: config.Sources{Reviews: name}})
	}
	if _, err := LoadLayered(layers); err == nil || !strings.Contains(err.Error(), "8388608") {
		t.Fatalf("want a refusal at the second layer, got %v", err)
	}
}
