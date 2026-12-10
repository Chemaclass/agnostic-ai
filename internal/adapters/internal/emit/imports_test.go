package emit

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestSupportsFileImports(t *testing.T) {
	if !SupportsFileImports("claude") {
		t.Error("claude resolves @-imports and should report support")
	}
	for _, tgt := range []string{"codex", "amp", "warp", "gemini", "aider", "opencode"} {
		if SupportsFileImports(tgt) {
			t.Errorf("%s does not resolve @-imports and must not report support", tgt)
		}
	}
}

func TestApplyImportMode_PassthroughLeavesBodyUnchanged(t *testing.T) {
	body := "# Project\n\n@docs/architecture.md\n@docs/errors.md\n"
	for _, mode := range []string{ImportModePassthrough, "", "bogus"} {
		got, err := ApplyImportMode(body, mode)
		if err != nil {
			t.Fatalf("mode %q: unexpected error: %v", mode, err)
		}
		if got != body {
			t.Errorf("mode %q changed body:\n%s", mode, got)
		}
	}
}

func TestApplyImportMode_StripDropsImportLines(t *testing.T) {
	body := "# Project\n\nGuidance.\n\n@docs/architecture.md\n@docs/errors.md\n"
	got, err := ApplyImportMode(body, ImportModeStrip)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "@docs/") {
		t.Errorf("strip left an import line:\n%s", got)
	}
	if !strings.Contains(got, "Guidance.") {
		t.Errorf("strip dropped prose:\n%s", got)
	}
}

func TestApplyImportMode_StripKeepsEmailLikeProse(t *testing.T) {
	// A lone @token is an import; an @mention inside a sentence is not.
	body := "Ping @alice for review.\n@docs/architecture.md\n"
	got, err := ApplyImportMode(body, ImportModeStrip)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "Ping @alice for review.") {
		t.Errorf("strip removed prose @mention:\n%s", got)
	}
	if strings.Contains(got, "@docs/architecture.md") {
		t.Errorf("strip left the import line:\n%s", got)
	}
}

func TestApplyImportMode_InlineEmbedsFileContent(t *testing.T) {
	dir := testutil.TempCwd(t)
	testutil.WriteFile(t, filepath.Join(dir, "docs", "architecture.md"), "# Architecture\n\nLayered.\n")

	body := "# Project\n\n@docs/architecture.md\n"
	got, err := ApplyImportMode(body, ImportModeInline)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Layered.", "agnostic-ai:import:start docs/architecture.md", "agnostic-ai:import:end"} {
		if !strings.Contains(got, want) {
			t.Errorf("inline missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "@docs/architecture.md\n") {
		t.Errorf("inline left the raw import line:\n%s", got)
	}
}

func TestApplyImportMode_InlineErrorsOnMissingFile(t *testing.T) {
	testutil.TempCwd(t)
	_, err := ApplyImportMode("@docs/missing.md\n", ImportModeInline)
	if err == nil {
		t.Fatal("want error for missing import target")
	}
	pathErr, ok := errors.AsType[*fs.PathError](err)
	if !ok || pathErr.Path != "docs/missing.md" || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("error should name the path as the line spells it, got: %v", err)
	}
}

// The system names a file it cannot read as the path it was given, which
// on Windows has backslashes, while the `@path` line has slashes.
func TestAsWritten_NamesAFailedReadAsTheImportLineSpellsIt(t *testing.T) {
	const opened, ref = `docs\missing.md`, "docs/missing.md"

	err := asWritten(&fs.PathError{Op: "open", Path: opened, Err: fs.ErrNotExist}, opened, ref)

	if got, want := err.Error(), "open docs/missing.md: "+fs.ErrNotExist.Error(); got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the error no longer says the file is missing: %v", err)
	}
}

func TestAsWritten_KeepsAnyOtherError(t *testing.T) {
	const opened, ref = `docs\x.md`, "docs/x.md"
	system := &fs.PathError{Op: "open", Path: opened, Err: fs.ErrPermission}
	for name, err := range map[string]error{
		"a refusal":                        projectfs.RefuseRead(opened, "refusing to read %s: it is a link", opened),
		"a failure at another path":        &fs.PathError{Op: "open", Path: `C:\real\x.md`, Err: fs.ErrNotExist},
		"an error that wraps the system's": fmt.Errorf("read %s: %w", opened, system),
	} {
		if got := asWritten(err, opened, ref); got != err { //nolint:errorlint // asserts the same error value comes back, not a copy
			t.Errorf("%s: got %v, want it unchanged: %v", name, got, err)
		}
	}
}

func TestRestoreImportInlines_RoundTripsInlineMode(t *testing.T) {
	dir := testutil.TempCwd(t)
	testutil.WriteFile(t, filepath.Join(dir, "docs", "architecture.md"), "# Architecture\n\nLayered.\n")

	body := "# Project\n\n@docs/architecture.md\n\nMore.\n"
	inlined, err := ApplyImportMode(body, ImportModeInline)
	if err != nil {
		t.Fatal(err)
	}
	if got := restoreImportInlines(inlined); got != body {
		t.Errorf("round-trip mismatch.\nwant %q\ngot  %q", body, got)
	}
}
