package integration

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var architecturePackageRow = regexp.MustCompile("^\\| `internal/([^/`]+)/` \\|")

func TestDocs_ArchitectureBoundariesListEveryInternalPackage(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "docs", "internal", "architecture.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(data), "\n## Boundaries\n")
	if !found {
		t.Fatal("docs/internal/architecture.md has no Boundaries section")
	}
	if end := strings.Index(section, "\n## "); end >= 0 {
		section = section[:end]
	}
	documented := map[string]bool{}
	for line := range strings.SplitSeq(section, "\n") {
		match := architecturePackageRow.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		if documented[match[1]] {
			t.Errorf("Boundaries lists internal/%s/ twice: %s", match[1], line)
		}
		documented[match[1]] = true
	}
	entries, err := os.ReadDir(filepath.Join(root, "internal"))
	if err != nil {
		t.Fatal(err)
	}
	var onDisk []string
	for _, entry := range entries {
		if entry.IsDir() {
			onDisk = append(onDisk, entry.Name())
		}
	}
	for _, name := range onDisk {
		if !documented[name] {
			t.Errorf("internal/%s/ has no row in the Boundaries table of docs/internal/architecture.md", name)
		}
	}
	for name := range documented {
		if !slices.Contains(onDisk, name) {
			t.Errorf("Boundaries lists internal/%s/, which does not exist: delete its row", name)
		}
	}
}
