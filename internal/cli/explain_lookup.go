package cli

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// findExplainSpec resolves input as findSpecEntry does, then accepts a
// shorter spelling when exactly one spec answers to it.
func findExplainSpec(input string, b spec.Bundle) (spec.Entry, error) {
	e, err := findSpecEntry(input, b)
	if err == nil {
		return e, nil
	}
	return shortSpecFallback(input, input, b.All(), specFileKey, err)
}

// specFileKey tells two spec files apart. specLayerKey treats the layers
// of one spec as that spec.
func specFileKey(e spec.Entry) string  { return string(e.Kind) + "\x00" + filepath.ToSlash(e.Path) }
func specLayerKey(e spec.Entry) string { return string(e.Kind) + "\x00" + e.Name }

// shortSpecFallback picks the one spec that input names by a shorter
// spelling: the spec name, its path without the extension, or a skill's
// folder. Several matches are listed, so the user picks one by path.
// With none, it returns notFound, the exact lookup's error. resolved is
// where the exact lookup read input, which differs under the user root.
func shortSpecFallback(input, resolved string, all []spec.Entry, key func(spec.Entry) string, notFound error) (spec.Entry, error) {
	if strings.HasPrefix(input, "builtin:") {
		return spec.Entry{}, notFound
	}
	// A file on disk that is no spec keeps the exact lookup's answer. A
	// folder may still be a skill's.
	if info, statErr := os.Stat(resolved); statErr == nil && !info.IsDir() {
		return spec.Entry{}, notFound
	}
	found := specsSpelledShort(input, all, key)
	switch len(found) {
	case 0:
		return spec.Entry{}, notFound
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
// Entries that share a key count once.
func specsSpelledShort(input string, all []spec.Entry, key func(spec.Entry) string) []spec.Entry {
	rel := filepath.ToSlash(filepath.Clean(input))
	if rel == "." || rel != ".." && !filealias.RelativePathBelow(filepath.FromSlash(rel)) {
		return nil
	}
	// An absolute input names one place, so it must equal the stem or
	// the folder. A relative one may also end it.
	absolute := filepath.IsAbs(input)
	endsIn := func(p string) bool { return p == rel || (!absolute && strings.HasSuffix(p, "/"+rel)) }
	var found []spec.Entry
	seen := map[string]bool{}
	for _, e := range all {
		p := filepath.ToSlash(e.Path)
		if absolute {
			abs, err := filepath.Abs(e.Path)
			if err != nil {
				continue
			}
			p = filepath.ToSlash(abs)
		}
		match := e.Name == input || endsIn(strings.TrimSuffix(p, path.Ext(p)))
		if !match && path.Base(p) == "SKILL.md" {
			match = endsIn(path.Dir(p))
		}
		if k := key(e); match && !seen[k] {
			seen[k] = true
			found = append(found, e)
		}
	}
	return found
}
