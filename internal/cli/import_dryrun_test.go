package cli

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// TestImport_DryRunListsPathsNotContents asserts the new planning shape
// for `import --dry-run`: one line per file path that would be written,
// no file bodies. Closes the issue where dry-run dumped every body.
func TestImport_DryRunListsPathsNotContents(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	writeFile(t, filepath.Join(dir, "CLAUDE.md"), "## sliced\n\nbody\n")
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
		"version: 1\nsources:\n  rules: rules\n  agents: agents\n  skills: skills\n  hooks: hooks\n  mcps: mcps\n  commands: commands\ntargets: [claude]\n")

	stdout := captureStdout(t, func() {
		root := NewRootCmd("test")
		root.SetArgs([]string{"import", "claude", "--dry-run"})
		if err := root.Execute(); err != nil {
			t.Fatalf("execute: %v", err)
		}
	})

	if !strings.Contains(stdout, "would write ") {
		t.Errorf("expected 'would write <path>' lines, got:\n%s", stdout)
	}
	if !strings.Contains(stdout, "dry-run:") {
		t.Errorf("expected dry-run summary line, got:\n%s", stdout)
	}
	if strings.Contains(stdout, "--- ") {
		t.Errorf("dry-run should not dump file contents anymore, got:\n%s", stdout)
	}
	// The rule body must not leak into stdout.
	if strings.Contains(stdout, "body") {
		t.Errorf("file content leaked into dry-run output:\n%s", stdout)
	}
	// No file should actually be written.
	if _, err := os.Stat(filepath.Join(dir, "rules", "sliced.md")); !os.IsNotExist(err) {
		t.Errorf("dry-run wrote a file: %v", err)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	return captureStream(t, &os.Stdout, fn)
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	return captureStream(t, &os.Stderr, fn)
}

// captureStream swaps *stream for a pipe while fn runs and returns what
// fn wrote to it.
func captureStream(t *testing.T, stream **os.File, fn func()) string {
	t.Helper()
	orig := *stream
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	*stream = w
	defer func() { *stream = orig }()

	done := make(chan struct{})
	var buf bytes.Buffer
	go func() {
		_, _ = io.Copy(&buf, r)
		close(done)
	}()
	fn()
	_ = w.Close()
	<-done
	return buf.String()
}

// snapshotProject maps every file and directory under root to its bytes
// (directories map to a marker), so a before and after comparison
// catches a written file, a created directory, and a changed mode.
func snapshotProject(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			out[rel] = "<dir " + info.Mode().String() + ">"
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out[rel] = info.Mode().String() + "\n" + string(data)
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return out
}

func assertProjectUnchanged(t *testing.T, before, after map[string]string) {
	t.Helper()
	for p, v := range after {
		if old, ok := before[p]; !ok {
			t.Errorf("dry-run created %s", p)
		} else if old != v {
			t.Errorf("dry-run changed %s", p)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			t.Errorf("dry-run removed %s", p)
		}
	}
}

// A permissions spec used to bypass the dry-run gate and land on disk.
func TestImport_DryRunDoesNotWritePermissionsSpec(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [windsurf]\n")
	writeFile(t, filepath.Join(dir, ".devin", "config.json"), `{"permissions":{"allow":["Read(src/**)"]}}`)
	before := snapshotProject(t, dir)

	silence(t)
	if _, err := runCLI(t, "import", "windsurf", "--dry-run"); err != nil {
		t.Fatalf("import: %v", err)
	}

	assertProjectUnchanged(t, before, snapshotProject(t, dir))
}

// Every importer write must pass through importWriteFile, or dry-run
// writes it to disk and the diff preview cannot attribute it. The local
// guard only puts back files importWriteFile wrote, inside the sandbox.
func TestImporters_WriteOnlyThroughImportWriteFile(t *testing.T) {
	files, err := filepath.Glob("import*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "import_write.go" || f == "import_preview.go" || f == "import_local_guard.go" || f == "import_tool_view.go" {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, call := range []string{"os.WriteFile(", "os.MkdirAll(", "os.Create(", "os.OpenFile("} {
			if strings.Contains(string(data), call) {
				t.Errorf("%s calls %s; use importWriteFile or importMkdirAll", f, call)
			}
		}
	}
}

// A later import stage reads a file an earlier stage only planned: codex
// quotes the frontmatter of the SKILL.md it just copied. Plain dry-run
// must plan it like a real import, keep path-only output, and write
// nothing (#1046).
func TestImport_DryRunPlansCodexSkillWithoutWriting(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	writeFile(t, filepath.Join(dir, ".agents", "skills", "deploy", "SKILL.md"),
		"---\nname: deploy\ndescription: Ship it #fast\n---\n\nbody\n")
	before := snapshotProject(t, dir)

	stdout := captureStdout(t, func() {
		if _, err := runCLI(t, "import", "codex", "--dry-run"); err != nil {
			t.Errorf("import: %v", err)
		}
	})

	want := "  would write " + filepath.Join(".agnostic-ai", "skills", "deploy", "SKILL.md") + "\n"
	if !strings.Contains(stdout, want) {
		t.Errorf("missing %q in:\n%s", want, stdout)
	}
	if !strings.Contains(stdout, "dry-run: 1 file would be written\n") {
		t.Errorf("unexpected summary:\n%s", stdout)
	}
	assertProjectUnchanged(t, before, snapshotProject(t, dir))
}

func TestImportWriteFile_RecordsAndSkipsPathsOutsideSandbox(t *testing.T) {
	testutil.TempCwd(t)
	sandbox, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "SKILL.md")
	previous := importRecording
	rec := &importRecorder{}
	importRecording = rec
	t.Cleanup(func() { importRecording = previous })

	files := (projectfs.Access{Writer: atomicfile.NewWriter(sandbox)}).WithPreviewWriteScope(sandbox, nil, nil)
	im := importer{files: files}
	paths := []string{outside, filepath.Join("..", "escape.md")}
	for _, path := range paths {
		if err := im.importWriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s reached disk outside the sandbox: %v", path, err)
		}
	}
	if err := im.importWriteFile("inside.md", []byte("x"), 0o644); err != nil {
		t.Fatalf("write inside: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(sandbox, "inside.md")); err != nil || string(got) != "x" {
		t.Errorf("inside.md = %q, %v, want x", got, err)
	}
	paths = append(paths, "inside.md")
	if len(rec.writes) != len(paths) {
		t.Fatalf("recorded %d writes, want %d", len(rec.writes), len(paths))
	}
	for i, path := range paths {
		if got := rec.writes[i].path; got != filepath.ToSlash(path) {
			t.Errorf("recorded path = %q, want %q", got, path)
		}
	}
}

// assertDryRunMatchesRealImport seeds two copies of one project and
// checks that `import <source> --dry-run`, the `--dry-run --diff` plan,
// and a real import agree: the same destinations, and the preview's
// final bytes equal what the real import writes.
func assertDryRunMatchesRealImport(t *testing.T, source string, seed func(t *testing.T, dir string)) {
	t.Helper()
	silence(t)
	previewDir := filepath.Join(t.TempDir(), "project")
	realDir := filepath.Join(t.TempDir(), "project")
	for _, dir := range []string{previewDir, realDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		testutil.Chdir(t, dir)
		seed(t, dir)
	}

	testutil.Chdir(t, previewDir)
	untouched := snapshotProject(t, previewDir)
	out := captureStdout(t, func() {
		if _, err := runCLI(t, "import", source, "--dry-run"); err != nil {
			t.Fatalf("dry-run: %v", err)
		}
	})
	listed := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if p, ok := strings.CutPrefix(strings.TrimSpace(line), "would write "); ok {
			listed[filepath.ToSlash(p)] = true
		}
	}
	preview, err := planImportPreview([]string{source})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if len(preview.entries) == 0 {
		t.Fatal("preview planned no writes")
	}
	if len(listed) != len(preview.entries) {
		t.Errorf("--dry-run listed %d paths, --diff planned %d", len(listed), len(preview.entries))
	}
	for _, e := range preview.entries {
		if !listed[e.path] {
			t.Errorf("--diff planned %s but --dry-run did not list it", e.path)
		}
	}
	if after := snapshotProject(t, previewDir); len(after) != len(untouched) {
		t.Errorf("dry-run changed the project: %d entries before, %d after", len(untouched), len(after))
	}

	testutil.Chdir(t, realDir)
	before := snapshotProject(t, realDir)
	if _, err := runCLI(t, "import", source); err != nil {
		t.Fatalf("real import: %v", err)
	}
	after := snapshotProject(t, realDir)
	for _, e := range preview.entries {
		got, err := os.ReadFile(filepath.Join(realDir, filepath.FromSlash(e.path)))
		if err != nil {
			t.Errorf("real import did not write %s: %v", e.path, err)
			continue
		}
		if !bytes.Equal(got, e.after) {
			t.Errorf("%s: preview planned\n%q\nreal import wrote\n%q", e.path, e.after, got)
		}
	}
	for p, v := range after {
		// Runtime state is separate from the import output the preview plans.
		if before[p] == v || strings.HasPrefix(v, "<dir") || filepath.ToSlash(p) == ".agnostic-ai/.sync-state" || filepath.ToSlash(p) == ".agnostic-ai/"+projectLockName || filepath.ToSlash(p) == ".gitignore" {
			continue
		}
		if !listed[filepath.ToSlash(p)] {
			t.Errorf("real import changed %s but --dry-run did not list it", p)
		}
	}
}
