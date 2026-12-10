package spec

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// includeLineRe matches a line holding only `@path`. Prose that merely
// mentions a handle never matches, because the whole line must be the token.
var includeLineRe = regexp.MustCompile(`^[ \t]*@(\S+)[ \t]*$`)

// resolveIncludes replaces each line of body that holds only `@path` with
// the content of that file, read from root. Lines inside a fenced code
// block stay as written. An included file is not searched for further
// includes. A path that is absolute or leaves root, or a file that cannot
// be read, is an error, so a dangling reference fails the load instead of
// shipping as text. So is a file Git ignores, which may hold secrets
// (see projectfs.CheckIgnoredInclude).
func resolveIncludes(body, root string) (string, error) {
	return newIncludeBudget().resolve(body, root)
}

// includeBudget holds what the specs resolved through it have included:
// each file is read once, and every line that inlines one counts its
// bytes against projectfs.MaxFileBytes, across all the specs that share it.
type includeBudget struct {
	read  map[string][]byte
	total int
}

func newIncludeBudget() *includeBudget { return &includeBudget{read: map[string][]byte{}} }

func (b *includeBudget) resolve(body, root string) (string, error) {
	lines := strings.Split(body, "\n")
	read := b.read
	for _, inc := range IncludeLines(lines) {
		ref := inc.Ref
		if !filepath.IsLocal(filepath.FromSlash(ref)) {
			return "", errs.Coded(errs.CodeSpecParse, "include @%s: the path must stay inside the project root", ref)
		}
		path := filepath.Join(root, filepath.FromSlash(ref))
		data, again := read[path]
		if !again {
			if err := projectfs.CheckLinkedRead(path, root); err != nil {
				return "", errs.Coded(errs.CodeSpecParse, "include @%s: the path must stay inside the project root: %w", ref, err)
			}
			if err := projectfs.CheckIgnoredInclude(path); err != nil {
				return "", errs.Coded(errs.CodeSpecParse, "include @%s: %w", ref, err)
			}
			var err error
			if data, err = ReadFile(path); err != nil {
				return "", errs.Coded(errs.CodeSpecParse, "include @%s: %w", ref, err)
			}
			read[path] = data
		}
		// Each line inlines its file again, so the cap is on the total.
		if b.total += len(data); b.total > projectfs.MaxFileBytes {
			return "", errs.Coded(errs.CodeSpecParse, "include @%s: the review specs include %d bytes in total by this line, over the limit of %d bytes", ref, b.total, projectfs.MaxFileBytes)
		}
		lines[inc.Line] = strings.TrimRight(string(normalizeLineEndings(data)), "\n")
	}
	return strings.Join(lines, "\n"), nil
}

// IncludeRefs returns the project-relative paths that body's `@path`
// lines inline, cleaned, skipping any that leave the project root.
func IncludeRefs(body string) []string {
	var out []string
	for _, inc := range IncludeLines(strings.Split(body, "\n")) {
		if filepath.IsLocal(filepath.FromSlash(inc.Ref)) {
			out = append(out, filepath.ToSlash(filepath.Clean(filepath.FromSlash(inc.Ref))))
		}
	}
	return out
}

// StripFrontmatter returns the body of a spec, even if its YAML is malformed.
func StripFrontmatter(data string) string {
	parts := scanFrontmatter([]byte(data))
	_, body, err := parts.decode()
	if err != nil {
		body = parts.body
	}
	return string(normalizeLineEndings(body))
}

// IncludeLine is a line index and the `@path` reference it holds.
type IncludeLine struct {
	Line int
	Ref  string
}

// IncludeLines finds the lines holding only `@path`, outside fenced code
// blocks.
func IncludeLines(lines []string) []IncludeLine {
	var out []IncludeLine
	fence := ""
	for i, line := range lines {
		if marker := fenceMarker(line); marker != "" {
			switch {
			case fence == "":
				fence = marker
			case strings.HasPrefix(marker, fence) && strings.TrimSpace(strings.TrimLeft(line, " ")[len(marker):]) == "":
				fence = ""
			}
			continue
		}
		if m := includeLineRe.FindStringSubmatch(line); fence == "" && m != nil {
			out = append(out, IncludeLine{i, m[1]})
		}
	}
	return out
}

// fenceMarker returns the run of three or more backticks or tildes that
// opens or closes a fenced code block on line, or "". A backtick run
// followed by another backtick is an inline code span, not a fence.
func fenceMarker(line string) string {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 || len(trimmed) < 3 {
		return ""
	}
	char := trimmed[0]
	if char != '`' && char != '~' {
		return ""
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == char {
		n++
	}
	if n < 3 || char == '`' && strings.Contains(trimmed[n:], "`") {
		return ""
	}
	return trimmed[:n]
}

func resolveEntryIncludes(entries []Entry, root string, budget *includeBudget) error {
	// Ask Git about every included file at once, not as each line is read.
	var paths []string
	for i := range entries {
		for _, ref := range IncludeRefs(entries[i].Body) {
			paths = append(paths, filepath.Join(root, filepath.FromSlash(ref)))
		}
	}
	defer projectfs.PrimeIncludedFiles(paths)()
	for i := range entries {
		body, err := budget.resolve(entries[i].Body, root)
		if err != nil {
			return fmt.Errorf("%s: %w", entries[i].Path, err)
		}
		if body != entries[i].Body {
			entries[i].Body, entries[i].BodyLine = body, 0
		}
	}
	return nil
}
