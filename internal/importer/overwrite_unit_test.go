package importer

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// The signal handler exits without running defers, so it removes the
// held files through its release callback, and the process streams stay
// as they were.
func TestWithHeldOutput_ReleaseRestoresStderrAndRemovesHeldFiles(t *testing.T) {
	stderr := os.Stderr
	var held []string
	im := newDefaultImportTestImporter()
	_ = withHeldOutput(im.output(), os.Stdout, os.Stderr, func(output heldImportOutput) (bool, error) {
		for _, stream := range []io.Writer{output.stdout, output.stderr} {
			if file, ok := stream.(*os.File); ok {
				held = append(held, file.Name())
			}
		}
		output.release()
		return false, nil
	})

	if len(held) != 2 {
		t.Fatalf("the run held its output in %d files, want 2", len(held))
	}
	if os.Stderr != stderr {
		t.Error("stderr still points at the held file")
	}
	for _, p := range held {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("held file %s is still there: %v", p, err)
		}
	}
}

// A source directory configured as an absolute path is guarded like a
// relative one: the directory and a write into it compare as one key.
func TestReplacesSpec_GuardsAnAbsoluteSourceDir(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	skills := filepath.Join(dir, "specs", "skills")
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\nsources:\n  skills: "+filepath.ToSlash(skills)+"\n")
	spec := filepath.Join(skills, "review", "SKILL.md")
	writeFile(t, spec, handSkill)

	im := Importer{}
	for _, path := range []string{spec, "specs/skills/review/SKILL.md"} {
		e := ImportPreviewEntry{
			Path: filepath.ToSlash(path), Existed: true, replaced: true,
			Before: []byte(handSkill), After: []byte(nativeSkill), Sources: []string{"claude"},
		}
		if !im.replacesSpec(&e, importSpecDirs("."), nil) {
			t.Errorf("%s: a write into the absolute source dir does not count as replacing a spec", path)
		}
	}
}

func TestImportTransaction_RollbackRemovesNewFileWrittenThroughDirectoryAlias(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	external := t.TempDir()
	shared := filepath.Join(external, "shared")
	alias := filepath.Join(external, "alias")
	if err := os.Mkdir(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := createImportSourceAlias(shared, alias); err != nil {
		t.Fatal(err)
	}
	viaAlias := filepath.Join(alias, "foo.md")
	viaTarget := filepath.Join(shared, "foo.md")
	txn := importTransaction{files: map[string]*savedImportFile{}}
	if err := txn.saveFile(viaAlias); err != nil {
		t.Fatal(err)
	}
	writeFile(t, viaAlias, "First import.\n")
	if err := txn.saveFile(viaTarget); err != nil {
		t.Fatal(err)
	}
	writeFile(t, viaTarget, "Second import.\n")
	entries, err := txn.entries(&ImportRecorder{Writes: []importPlannedWrite{{Path: viaAlias}, {Path: viaTarget}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Existed {
			t.Errorf("new destination was marked as existing: %s", entry.Path)
		}
	}
	if err := txn.rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(viaTarget); !os.IsNotExist(err) {
		t.Errorf("rollback left a new file through its alias: %v", err)
	}
}

func TestImportRecorder_KeepsParallelWritesWithTheirRuns(t *testing.T) {
	for _, source := range []string{"claude", "codex"} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			rec := &ImportRecorder{}
			im := Importer{Run: &ImportRun{Recorder: rec}}
			rec.BeginSource(source)
			path := filepath.Join(t.TempDir(), "rule.md")
			if err := im.merging().writeImportAs("overlay", path, []byte(source), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := im.ImportWriteFile(path, []byte("final "+source), 0o644); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(rec.Order, []string{source}) {
				t.Errorf("source order = %v, want only %q", rec.Order, source)
			}
			if len(rec.Writes) != 2 {
				t.Fatalf("recorded %d writes, want 2", len(rec.Writes))
			}
			first, second := rec.Writes[0], rec.Writes[1]
			if first.Source != "overlay" || !first.Merge || string(first.data) != source {
				t.Errorf("merge from overlay = %#v, want %q", first, source)
			}
			if second.Source != source || second.Merge || string(second.data) != "final "+source {
				t.Errorf("ordinary write = %#v, want final %s bytes", second, source)
			}
		})
	}
}

func TestGuardedImport_AppendsFailedChildRecordsToParent(t *testing.T) {
	testutil.TempCwd(t)
	const kept = ".agnostic-ai/rules/kept.md"
	const added = ".agnostic-ai/rules/added.md"
	writeFile(t, kept, "Original\n")
	parent := &ImportRecorder{Order: []string{"parent"}}
	out := (&Importer{}).output()
	access := NewImportPreviewAccess(nil, out, projectfs.Access{})
	access.Run.Recorder = parent
	runErr := errors.New("stop child")
	run := func(child ImportPreviewAccess) error {
		im := child.Importer()
		rec := im.Recorder()
		rec.BeginSource("first")
		if err := im.merging().ImportWriteFile(kept, []byte("Changed\n"), 0o644); err != nil {
			return err
		}
		rec.BeginSource("second")
		if err := im.ImportWriteFile(added, []byte("New\n"), 0o644); err != nil {
			return err
		}
		return runErr
	}
	err := RunGuardedImport(false, ImportOverwriteRemedy, run, access, out)
	if !errors.Is(err, runErr) || !errors.Is(err, ErrImportUndone) {
		t.Errorf("guarded import error = %v, want the rolled-back child error", err)
	}
	if got := readFile(t, kept); got != "Original\n" {
		t.Errorf("restored file = %q, want its original bytes", got)
	}
	if _, err := os.Stat(added); !os.IsNotExist(err) {
		t.Errorf("new file remains after rollback: %v", err)
	}

	im := access.Importer()
	if im.transaction() != nil {
		t.Error("child transaction reached the parent")
	}
	if err := im.ImportWriteFile(".agnostic-ai/rules/tail.md", []byte("Parent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if want := []string{"parent", "first", "second"}; !slices.Equal(parent.Order, want) {
		t.Errorf("source order = %v, want %v", parent.Order, want)
	}
	if len(parent.Writes) != 3 {
		t.Fatalf("parent has %d writes, want two child writes followed by the parent write", len(parent.Writes))
	}
	first, second, tail := parent.Writes[0], parent.Writes[1], parent.Writes[2]
	if first.Path != kept || first.Source != "first" || !first.Merge ||
		second.Path != added || second.Source != "second" || second.Merge ||
		tail.Path != ".agnostic-ai/rules/tail.md" || tail.Source != "second" || tail.Merge {
		t.Errorf("recorded writes have the wrong paths or attribution: %#v", parent.Writes)
	}
}
