package integration

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	architecturePackageRow  = regexp.MustCompile("^\\| `internal/([^/`]+)/`\\s*\\|")
	architecturePackageLead = regexp.MustCompile("^\\|\\s*`internal/")
)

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
	documented := map[string]string{}
	for line := range strings.SplitSeq(section, "\n") {
		if !architecturePackageLead.MatchString(line) {
			continue
		}
		match := architecturePackageRow.FindStringSubmatch(line)
		if match == nil {
			t.Errorf("Boundaries row does not start with one `internal/<dir>/` path: %s", line)
			continue
		}
		if first, dup := documented[match[1]]; dup {
			t.Errorf("Boundaries lists internal/%s/ twice: %s and %s", match[1], first, line)
		}
		documented[match[1]] = line
	}
	entries, err := os.ReadDir(filepath.Join(root, "internal"))
	if err != nil {
		t.Fatal(err)
	}
	onDisk := map[string]bool{}
	for _, entry := range entries {
		if entry.IsDir() && holdsGoFile(t, filepath.Join(root, "internal", entry.Name())) {
			onDisk[entry.Name()] = true
		}
	}
	for name := range onDisk {
		if _, ok := documented[name]; !ok {
			t.Errorf("internal/%s/ has no row in the Boundaries table of docs/internal/architecture.md", name)
		}
	}
	for name, line := range documented {
		if !onDisk[name] {
			t.Errorf("Boundaries lists internal/%s/, which holds no Go package: delete its row: %s", name, line)
		}
	}
}

func holdsGoFile(t *testing.T, dir string) bool {
	t.Helper()
	found := false
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".go") {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}
