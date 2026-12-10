package projectfs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// folderLinkLayout gives project two folder links, one to a folder Git
// ignores and one out of the project, and returns where each leads.
func folderLinkLayout(t *testing.T) (project, ignored, outside string) {
	t.Helper()
	project = ignoredLinkProject(t)
	ignored = filepath.Join(project, "private")
	outside = t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "notes.md"), []byte("Outside notes.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, "private", filepath.Join(project, "prompts"))
	testutil.SymlinkOrSkip(t, outside, filepath.Join(project, "out"))
	return project, ignored, outside
}

// readAnswer is what ReadLinkedFile gives for path: its text, or the
// kind of its error with the project's paths left out.
func readAnswer(access Access, path string, roots ...string) string {
	data, err := access.ReadLinkedFile(path, roots...)
	if err == nil {
		return "read: " + string(data)
	}
	if _, refused := errors.AsType[*LinkRefusal](err); refused {
		return "refused"
	}
	return "error"
}

// A real run, with no preview copy, reads a file through a folder link
// to a folder Git ignores and refuses one through a folder link out of
// the project, as before the preview mapping (#4597).
func TestReadLinkedFile_ReadsThroughFolderLinksAsBeforeOutsideAPreview(t *testing.T) {
	project, _, _ := folderLinkLayout(t)
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)
	if got := readAnswer(Access{}, filepath.Join(project, "prompts", "notes.md"), project); got != "read: API_KEY=abc\n" {
		t.Errorf("through the link to an ignored folder: %s", got)
	}
	if got := readAnswer(Access{}, filepath.Join(project, "out", "notes.md"), project); got != "refused" {
		t.Errorf("through the link out of the project: %s", got)
	}
}

// A preview copy holds a folder link no run writes through as a link to
// the folder itself. A read through it gives the real run's answer: the
// file the real run reads, or the refusal it gives in its words (#4597,
// #4617).
func TestReadLinkedFile_ReadsThroughACopyLinkToTheRealFolderAsTheProject(t *testing.T) {
	project, ignored, outside := folderLinkLayout(t)
	copyRoot := t.TempDir()
	testutil.SymlinkOrSkip(t, ignored, filepath.Join(copyRoot, "prompts"))
	testutil.SymlinkOrSkip(t, outside, filepath.Join(copyRoot, "out"))
	access := (Access{}).WithPreviewCopies(map[string]string{copyRoot: project})
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)

	if got := readAnswer(access, filepath.Join(copyRoot, "prompts", "notes.md"), copyRoot); got != "read: API_KEY=abc\n" {
		t.Errorf("through the copy's link to the ignored folder: %s", got)
	}
	_, err := access.ReadLinkedFile(filepath.Join(copyRoot, "out", "notes.md"), copyRoot)
	if _, refused := errors.AsType[*LinkRefusal](err); !refused || !strings.Contains(err.Error(), project) {
		t.Errorf("through the copy's link out of the project: %v, want the project's refusal", err)
	}
}

// A file the copy holds as a plain file, where the project's link leads
// elsewhere, is no read of the project's file: the copy's own answer
// stands.
func TestReadLinkedFile_KeepsTheCopyAnswerForAFileThatLandsElsewhere(t *testing.T) {
	project, _, _ := folderLinkLayout(t)
	copyRoot := t.TempDir()
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "notes.md"), []byte("Other.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, other, filepath.Join(copyRoot, "prompts"))
	access := (Access{}).WithPreviewCopies(map[string]string{copyRoot: project})
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)

	if got := readAnswer(access, filepath.Join(copyRoot, "prompts", "notes.md"), copyRoot); got != "refused" {
		t.Errorf("a copy link that lands elsewhere: %s, want refused", got)
	}
}
