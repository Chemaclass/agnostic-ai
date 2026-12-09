package emit

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// File-import resolution modes for the shared entry-point body. They
// govern how `@path` lines reach targets that cannot follow them. See
// config.SyncConfig.ResolveImports.
const (
	ImportModePassthrough = "passthrough"
	ImportModeStrip       = "strip"
	ImportModeInline      = "inline"
)

func FileImportSupportFor(target string) bool {
	return declarationsFor(target).FileImports
}

// SupportsFileImports reports whether target's CLI resolves `@path`
// file-import lines in its entry-point file.
func SupportsFileImports(target string) bool {
	return FileImportSupportFor(target)
}

// Sentinel markers wrapping a resolved import in inline mode. The start
// marker carries the original `@path` so import can rebuild the lone
// `@path` line, keeping the AGNOSTIC_AI.md round-trip lossless.
const (
	importInlineStartFmt = "<!-- agnostic-ai:import:start %s -->"
	importInlineEnd      = "<!-- agnostic-ai:import:end -->"
)

// importInlineBlockRe matches a sentinel-wrapped resolved import, capturing
// the original path from the start marker.
var importInlineBlockRe = regexp.MustCompile(`(?s)<!-- agnostic-ai:import:start (\S+) -->\n.*?\n<!-- agnostic-ai:import:end -->`)

// ApplyImportMode rewrites lone `@path` file-import lines in body per mode
// for a target that cannot resolve them. A line inside a code fence is an
// example and stays. passthrough (and any unknown mode) returns body
// unchanged. strip drops the lines. inline replaces
// each with the referenced file's content wrapped in a sentinel block
// that import restores to the original `@path` line.
func ApplyImportMode(body, mode string) (string, error) {
	return (*Session)(nil).applyImportMode(body, mode)
}

func (s *Session) applyImportMode(body, mode string) (string, error) {
	switch mode {
	case ImportModeStrip:
		return stripImportLines(body), nil
	case ImportModeInline:
		return s.inlineImportLines(body)
	default:
		return body, nil
	}
}

// stripImportLines drops every lone `@path` import line from body.
func stripImportLines(body string) string {
	lines := strings.Split(body, "\n")
	drop := map[int]bool{}
	for _, imp := range spec.IncludeLines(lines) {
		drop[imp.Line] = true
	}
	out := lines[:0]
	for i, ln := range lines {
		if !drop[i] {
			out = append(out, ln)
		}
	}
	return strings.Join(out, "\n")
}

type ImportSpan struct {
	Path  string
	Start int
	End   int
}

func ApplyImportModeWithSpans(body, mode string) (string, []ImportSpan, error) {
	return (*Session)(nil).ApplyImportModeWithSpans(body, mode)
}

func (s *Session) ApplyImportModeWithSpans(body, mode string) (string, []ImportSpan, error) {
	if mode != ImportModeInline {
		text, err := s.applyImportMode(body, mode)
		return text, nil, err
	}
	return s.inlineImportLinesWithSpans(body)
}

func (s *Session) inlineImportLines(body string) (string, error) {
	text, _, err := s.inlineImportLinesWithSpans(body)
	return text, err
}

func (s *Session) inlineImportLinesWithSpans(body string) (string, []ImportSpan, error) {
	lines := strings.Split(body, "\n")
	imports := spec.IncludeLines(lines)
	byLine := make(map[int]string, len(imports))
	for _, imp := range imports {
		byLine[imp.Line] = imp.Ref
	}
	var out strings.Builder
	var spans []ImportSpan
	read := map[string][]byte{}
	total := 0
	opened := make([]string, 0, len(imports))
	for _, imp := range imports {
		opened = append(opened, filepath.FromSlash(imp.Ref))
	}
	defer s.ProjectFileAccess().PrimeImportedFiles(opened, ".")()
	for i, line := range lines {
		if i > 0 {
			out.WriteByte('\n')
		}
		ref, ok := byLine[i]
		if !ok {
			out.WriteString(line)
			continue
		}
		opened := filepath.FromSlash(ref)
		data, again := read[ref]
		if !again {
			var err error
			if data, err = s.ProjectFileAccess().ReadImportedFile(opened, "."); err != nil {
				return "", nil, asWritten(err, opened, ref)
			}
			read[ref] = data
		}
		// Each line inlines its file again, so a line repeated or a few
		// large files can multiply one limit's worth of bytes.
		inlined := fmt.Sprintf(importInlineStartFmt+"\n%s\n"+importInlineEnd, ref, strings.TrimRight(string(data), "\n"))
		if total += len(inlined); total > projectfs.MaxFileBytes {
			return "", nil, fmt.Errorf("@%s: the imports inline %d bytes by this line, over the limit of %d bytes in total", ref, total, projectfs.MaxFileBytes)
		}
		start := out.Len()
		out.WriteString(inlined)
		spans = append(spans, ImportSpan{Path: ref, Start: start, End: out.Len()})
	}
	return out.String(), spans, nil
}

// asWritten returns err, a failed read of the `@path` line ref at
// opened, naming the file as the line spells it. The system names the
// path it was given, which on Windows has backslashes the user never
// wrote. Any other error is returned as is: a refusal names the path
// lint finds the file by, and an error about another path says where
// the line leads.
func asWritten(err error, opened, ref string) error {
	pathErr, ok := err.(*fs.PathError) //nolint:errorlint // an error that wraps the system's keeps its own text
	if !ok || pathErr.Path != opened {
		return err
	}
	return &fs.PathError{Op: pathErr.Op, Path: ref, Err: pathErr.Err}
}

// restoreImportInlines rewrites every sentinel-wrapped resolved import
// back to its lone `@path` line, so an entry-point emitted in inline mode
// round-trips to the canonical body on import. Returns body unchanged
// when it carries no inline blocks.
func restoreImportInlines(body string) string {
	return importInlineBlockRe.ReplaceAllString(body, "@$1")
}
