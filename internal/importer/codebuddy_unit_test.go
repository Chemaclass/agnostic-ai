package importer

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestImportCodebuddySettings_ErrorsUseTheConfiguredPath(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(".codebuddy", "settings.json")
	full := filepath.Join(root, path)
	if err := os.MkdirAll(full, 0o755); err != nil {
		t.Fatal(err)
	}
	err := importCodebuddySettings(root, path, rootSources())
	var pathErr *fs.PathError
	if !errors.As(err, &pathErr) {
		t.Fatalf("error = %v, want a wrapped filesystem error", err)
	}
	if want := "read " + path + ": " + pathErr.Error(); err.Error() != want || pathErr.Path != full {
		t.Errorf("error = %q with read path %q, want %q with read path %q", err, pathErr.Path, want, full)
	}

	if err := os.Remove(full); err != nil {
		t.Fatal(err)
	}
	writeFile(t, full, "{")
	err = importCodebuddySettings(root, path, rootSources())
	var syntax *json.SyntaxError
	if !errors.As(err, &syntax) {
		t.Fatalf("error = %v, want a wrapped JSON syntax error", err)
	}
	if want := "parse " + path + ": " + syntax.Error(); err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
}
