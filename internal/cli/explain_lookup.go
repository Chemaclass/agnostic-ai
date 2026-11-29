package cli

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// findExplainSpec resolves input as findSpecEntry does, then accepts a
// shorter spelling when exactly one spec answers to it: the spec name,
// its path without the extension, or a skill's folder. Several matches
// are listed, so the user picks one by path.
func findExplainSpec(input string, b spec.Bundle) (spec.Entry, error) {
	e, err := findSpecEntry(input, b)
	if err == nil || strings.HasPrefix(input, "builtin:") {
		return e, err
	}
	// A file on disk that is no spec keeps findSpecEntry's answer. A
	// folder may still be a skill's.
	if info, statErr := os.Stat(input); statErr == nil && !info.IsDir() {
		return e, err
	}
	found := specsSpelledShort(input, b.All())
	switch len(found) {
	case 0:
		return e, err
	case 1:
		return found[0], nil
	}
	hints := make([]string, 0, len(found))
	for _, f := range found {
		hints = append(hints, entrySourceText(f))
	}
	slices.Sort(hints)
	return spec.Entry{}, fmt.Errorf("spec %q matches several specs. Did you mean: %s", input, strings.Join(hints, ", "))
}

// specsSpelledShort lists the specs input names without spelling out
// their file: by name, by path without the extension, or by skill folder.
func specsSpelledShort(input string, all []spec.Entry) []spec.Entry {
	rel := filepath.ToSlash(filepath.Clean(input))
	if filepath.IsAbs(input) || rel == "." || strings.HasPrefix(rel, "../") {
		return nil
	}
	endsIn := func(p string) bool { return p == rel || strings.HasSuffix(p, "/"+rel) }
	var found []spec.Entry
	seen := map[string]bool{}
	for _, e := range all {
		p := filepath.ToSlash(e.Path)
		match := e.Name == input || endsIn(strings.TrimSuffix(p, path.Ext(p)))
		if !match && path.Base(p) == "SKILL.md" {
			match = endsIn(path.Dir(p))
		}
		key := string(e.Kind) + "\x00" + p
		if match && !seen[key] {
			seen[key] = true
			found = append(found, e)
		}
	}
	return found
}
