package importer

import (
	"errors"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

func TestImportSourceCopies_KeepMappingsSeparate(t *testing.T) {
	project := t.TempDir()
	source := filepath.Join(project, "source")
	original := filepath.Join(source, "rule.md")
	firstShadow := filepath.Join(project, "preview-first")
	secondShadow := filepath.Join(t.TempDir(), "preview-second")
	firstSource := filepath.Join(firstShadow, "source-copy")
	secondSource := filepath.Join(secondShadow, "source-copy")
	firstCopies := []projectfs.PreviewSourceCopy{
		{Original: source, Shadow: firstSource, Physical: config.ResolveSourceExisting(source)},
		{Original: project, Shadow: firstShadow, Physical: config.ResolveSourceExisting(project), Project: true},
	}
	first := (projectfs.Access{}).WithPreviewSourceCopies(firstCopies)
	second := first.WithPreviewSourceCopies([]projectfs.PreviewSourceCopy{
		{Original: source, Shadow: secondSource, Physical: config.ResolveSourceExisting(source)},
		{Original: project, Shadow: secondShadow, Physical: config.ResolveSourceExisting(project), Project: true},
	})
	firstCopies[0].Shadow = secondSource

	for _, tc := range []struct {
		name, shadow, want string
		files              projectfs.Access
	}{
		{name: "first preview", shadow: firstShadow, want: filepath.Join(firstSource, "rule.md"), files: first},
		{name: "second preview", shadow: secondShadow, want: filepath.Join(secondSource, "rule.md"), files: second},
		{name: "ordinary", shadow: project, want: original},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			im := Importer{Files: tc.files}
			if got := im.importSourcePath(tc.shadow, original); got != tc.want {
				t.Errorf("source path = %q, want %q", got, tc.want)
			}
			if got := im.ImportPreviewSourcePath(tc.want); got != tc.want {
				t.Errorf("already mapped path = %q, want %q", got, tc.want)
			}
			if got := im.importOriginalSourcePath(tc.want); got != original {
				t.Errorf("original path = %q, want %q", got, original)
			}
			if got := im.ImportProjectFilesRoot(tc.shadow); got != project {
				t.Errorf("project files root = %q, want %q", got, project)
			}
			if got := im.importOriginalSourcePath("relative.md"); got != "relative.md" {
				t.Errorf("relative path = %q, want relative.md", got)
			}

			cause := &fs.PathError{Op: "open", Path: tc.want, Err: fs.ErrNotExist}
			want := (&fs.PathError{Op: "open", Path: original, Err: fs.ErrNotExist}).Error()
			got := im.PreviewPathsInError(cause)
			if got.Error() != want || !errors.Is(got, fs.ErrNotExist) {
				t.Errorf("rewritten error = %v, want %q wrapping the missing-file error", got, want)
			}
			if tc.want == original {
				if _, wrapped := errors.AsType[previewPathError](got); wrapped || !errors.Is(got, cause) {
					t.Errorf("ordinary path changed the error: %v", got)
				}
				return
			}
			again := im.PreviewPathsInError(got)
			unwrapped := errors.Unwrap(again)
			if _, wrapped := errors.AsType[previewPathError](unwrapped); wrapped || !errors.Is(unwrapped, cause) || again.Error() != want {
				t.Errorf("rewritten error did not retain the original cause in one wrapper: %v", again)
			}
		})
	}
}

func TestImportSourceCopyPath_KeepsRecordOrderForPhysicalAliases(t *testing.T) {
	original := t.TempDir()
	preview := t.TempDir()
	aliasCopy := filepath.Join(preview, "alias")
	lexicalCopy := filepath.Join(preview, "lexical")
	im := Importer{Files: (projectfs.Access{}).WithPreviewSourceCopies([]projectfs.PreviewSourceCopy{
		{Original: filepath.Join(filepath.Dir(original), "project"), Shadow: filepath.Join(preview, "project"), Physical: config.ResolveSourceExisting(original), Project: true},
		{Original: filepath.Join(filepath.Dir(original), "alias"), Shadow: aliasCopy, Physical: config.ResolveSourceExisting(original)},
		{Original: original, Shadow: lexicalCopy, Physical: config.ResolveSourceExisting(original)},
	})}
	path := filepath.Join(original, "missing.md")
	if got, want := im.importSourceCopyPath(path), filepath.Join(aliasCopy, "missing.md"); got != want {
		t.Errorf("ledger lookup path = %q, want %q", got, want)
	}
	if got, want := im.ImportPreviewSourcePath(path), filepath.Join(lexicalCopy, "missing.md"); got != want {
		t.Errorf("forward remap path = %q, want %q", got, want)
	}
}
