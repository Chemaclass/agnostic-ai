package cli

import (
	"io"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// landingLocation names where target writes the listed specs, for a kind
// its adapter declares no folder for: their shared folder, or each file.
// It renders the target again per spec, so it reads only the specs the
// list shows. folderForOne is passed on to summarizeLocations.
func landingLocation(cfg *config.Config, b spec.Bundle, target string, entries []spec.Entry, folderForOne bool) string {
	view := *cfg
	view.OnUnsupported = "silent"
	defer adapters.SetWarner(adapters.Warner())
	adapters.SetWarner(io.Discard)
	defer adapters.SkipNotes()()

	var paths []string
	for _, e := range entries[:min(len(entries), 3)] {
		found, err := specContributions(target, e, b, bundleWithout(b, e), &view)
		if err != nil {
			return ""
		}
		for _, c := range found {
			paths = append(paths, filepath.ToSlash(c.Path))
		}
		if file, ok := entryPointRuleFile(&view, target, e, singleEntryBundle(e)); ok {
			paths = append(paths, filepath.ToSlash(file.Path))
		}
	}
	return summarizeLocations(paths, folderForOne)
}

// toolReadsLocationWidth is the least width of the location column in
// the "now reads" table.
const toolReadsLocationWidth = 22

// summarizeLocations names where paths live: their shared folder, or
// each file. With folderForOne, one file in a tool's kind folder is
// named by that folder too.
func summarizeLocations(paths []string, folderForOne bool) string {
	paths = slices.Compact(slices.Sorted(slices.Values(paths)))
	// One file inside a kind's folder of a tool, such as
	// .cursor/agents/reviewer.md, is shown as that folder, as several
	// files there are. A file one level down, such as .codex/config.toml,
	// and one outside a tool folder, such as src/AGENTS.md, keep their name.
	if folderForOne && len(paths) == 1 && strings.HasPrefix(paths[0], ".") && strings.Count(paths[0], "/") >= 2 {
		return path.Dir(paths[0]) + "/"
	}
	if len(paths) < 2 {
		return strings.Join(paths, "")
	}
	for dir := path.Dir(paths[0]); dir != "." && dir != "/"; dir = path.Dir(dir) {
		if !slices.ContainsFunc(paths, func(p string) bool { return !strings.HasPrefix(p, dir+"/") }) {
			return dir + "/"
		}
	}
	// Files in several places: name the folder of each group of files,
	// so .cursor/rules/a.mdc and AGENTS.md read as .cursor/rules/,
	// AGENTS.md, not as one rule's file for every rule.
	perDir := map[string]int{}
	for _, p := range paths {
		perDir[path.Dir(p)]++
	}
	var out []string
	for _, p := range paths {
		name := p
		if dir := path.Dir(p); dir != "." && (perDir[dir] > 1 || folderForOne && strings.HasPrefix(p, ".") && strings.Count(p, "/") >= 2) {
			name = dir + "/"
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return strings.Join(out, ", ")
}
