package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenUpdateMetadata_AllowsRenameWhileReading(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "current.json")
	if err := os.WriteFile(path, []byte("current"), 0o600); err != nil {
		t.Fatal(err)
	}
	reader, err := openUpdateMetadata(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close() })
	if err := os.Rename(path, filepath.Join(dir, "previous.json")); err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(reader); err != nil || string(got) != "current" {
		t.Errorf("held file = %q, %v, want the original bytes", got, err)
	}
}
