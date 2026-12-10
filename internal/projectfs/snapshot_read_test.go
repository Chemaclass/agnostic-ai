package projectfs

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/filetxn"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestEditSnapshot_WrittenIdentitySurvivesAnotherRename(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	file := filepath.Join(dir, "config.yaml")
	data := []byte("# chosen bytes\ntargets: [claude]\n")
	written, err := (filetxn.Snapshot{}).Replace(file, ReadWhole, data)
	if err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(dir, "renamed.yaml")
	if err := os.Rename(file, moved); err != nil {
		t.Fatal(err)
	}
	if err := written.Check(moved, ReadWhole); err != nil {
		t.Fatalf("own file identity depended on an obsolete pathname: %v", err)
	}
	got, err := os.ReadFile(moved)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Errorf("written bytes = %q", got)
	}
}

func TestEditSnapshot_RejectsIdenticalExternalReplacementAfterOwnWrite(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	file := filepath.Join(dir, "config.yaml")
	data := []byte("targets: [claude]\n")
	written, err := (filetxn.Snapshot{}).Replace(file, ReadWhole, data)
	if err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(dir, "editor.yaml")
	if err := os.WriteFile(external, data, written.Info().Mode().Perm()); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(external, written.Info().ModTime(), written.Info().ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(external, file); err != nil {
		t.Fatal(err)
	}
	if err := written.Check(file, ReadWhole); err == nil || !strings.Contains(err.Error(), "changed since") {
		t.Errorf("external replacement was adopted: %v", err)
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Errorf("external bytes changed: %q", got)
	}
}

func TestBuiltinChanges_AnchoredSnapshotRejectsIdenticalReplacement(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join("nested", "file")
	absolute := filepath.Join(root, path)
	testutil.WriteFile(t, absolute, "Keep this content.\n")
	before, err := filetxn.ReadSnapshot(absolute, ReadWhole)
	if err != nil {
		t.Fatal(err)
	}
	anchored, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = anchored.Close() }()
	if err := filetxn.CheckSnapshotAt(anchored, path, before); err != nil {
		t.Fatalf("unchanged native path: %v", err)
	}
	replacement := filepath.Join(root, "replacement")
	if err := os.WriteFile(replacement, before.Data(), before.Info().Mode().Perm()); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(replacement, before.Info().ModTime(), before.Info().ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, absolute); err != nil {
		t.Fatal(err)
	}
	if err := filetxn.CheckSnapshotAt(anchored, path, before); err == nil {
		t.Error("accepted replacement with different identity despite equal bytes, mode, and time")
	}
}
