package importer

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

func (im Importer) withClaudeWrites() Importer {
	scope := im.SourceScope()
	scope.claudeWrites = map[string]bool{}
	return im.WithSourceScope(scope)
}

// nativeRefPrefix is one Claude-native spec directory and the source
// directory import copied it into.
type nativeRefPrefix struct {
	native, source string
	flatSkills     map[string]string
}

// claudeRefPrefixes pairs each native directory with its source path.
func claudeRefPrefixes(src config.Sources, layout claudeLayout, flatSkills map[string]string) []nativeRefPrefix {
	var out []nativeRefPrefix
	for _, p := range []nativeRefPrefix{
		{native: layout.Skills, source: src.Skills, flatSkills: flatSkills},
		{native: layout.rules, source: src.Rules},
		{native: layout.Agents, source: src.Agents},
		{native: layout.Commands, source: src.Commands},
	} {
		if p.native != "" && p.source != "" {
			p.native = filepath.ToSlash(filepath.Clean(p.native))
			p.source = filepath.ToSlash(filepath.Clean(p.source))
			out = append(out, p)
		}
	}
	return out
}

// nativeRefRE matches a project-relative path in prose: a run of path
// characters that does not continue a longer word or path.
var nativeRefRE = regexp.MustCompile(`(^|[^\w./-])((?:\./)?\.?[\w-][\w./-]*)`)

// resolveClaudeNativeRefs points the imported specs' references to
// Claude-native spec paths at the sources import wrote. An `@` line in
// the entry file that imports an imported rule is dropped, since sync
// delivers that rule to every target. A native path with no imported
// spec behind it is reported and left as is.
func (im Importer) resolveClaudeNativeRefs(root string, src config.Sources, layout claudeLayout, written map[string]bool, flatSkills map[string]string) error {
	prefixes := claudeRefPrefixes(src, layout, flatSkills)
	entry := filepath.Clean(filepath.Join(root, AgnosticMainFile))
	rulesPrefix := filepath.ToSlash(filepath.Clean(layout.rules)) + "/"
	paths := slices.Sorted(maps.Keys(written))
	for _, path := range paths {
		if !strings.HasSuffix(path, ".md") {
			continue
		}
		data, err := im.readRegular(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		text := string(data)
		if path == entry {
			text = im.dropImportedRuleLines(root, text, rulesPrefix, filepath.ToSlash(filepath.Clean(src.Rules)), written)
		}
		for _, p := range prefixes {
			if strings.Contains(text, p.native+"/") {
				text = im.rewriteNativeRefs(root, path, text, prefixes)
				break
			}
		}
		if text == string(data) {
			continue
		}
		if err := im.ImportWriteFile(path, []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// dropImportedRuleLines removes each `@<rules dir>/<rule>` line whose rule
// this import wrote to the sources.
func (im Importer) dropImportedRuleLines(root, text, rulesPrefix, rulesSource string, written map[string]bool) string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		ref := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(line), "@"), "./")
		if strings.HasPrefix(strings.TrimSpace(line), "@") && strings.HasPrefix(ref, rulesPrefix) {
			rule := filepath.Clean(filepath.Join(im.importSourcePath(root, rulesSource), strings.TrimPrefix(ref, rulesPrefix)))
			if written[rule] {
				if n := len(out); n > 0 && strings.TrimSpace(out[n-1]) == "" {
					out = out[:n-1]
				}
				continue
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// rewriteNativeRefs swaps the native directory of each reference whose
// source counterpart exists, and reports the rest.
func (im Importer) rewriteNativeRefs(root, path, text string, prefixes []nativeRefPrefix) string {
	return nativeRefRE.ReplaceAllStringFunc(text, func(m string) string {
		sub := nativeRefRE.FindStringSubmatch(m)
		lead, ref := sub[1], sub[2]
		ref, trail := strings.TrimRight(ref, "."), ref[len(strings.TrimRight(ref, ".")):]
		dot := ""
		bare := ref
		if strings.HasPrefix(bare, "./") {
			dot, bare = "./", bare[2:]
		}
		for _, p := range prefixes {
			suffix, ok := strings.CutPrefix(bare, p.native+"/")
			if !ok || suffix == "" {
				continue
			}
			if name, file, _ := strings.Cut(suffix, "/"); file == "SKILL.md" {
				if flat := p.flatSkills[name]; flat != "" {
					suffix = flat
				}
			}
			mapped := p.source + "/" + suffix
			if _, err := os.Stat(im.importSourcePath(root, filepath.FromSlash(mapped))); err != nil {
				rel, relErr := filepath.Rel(root, path)
				if relErr != nil {
					rel = path
				}
				im.output().Summaryf("  ! %s names %s, which no imported spec replaces; left as is\n", filepath.ToSlash(rel), bare)
				return m
			}
			if filepath.IsAbs(filepath.FromSlash(mapped)) {
				dot = ""
			}
			return lead + dot + mapped + trail
		}
		return m
	})
}
