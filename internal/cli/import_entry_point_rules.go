package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// importInlinedEntryPointRules recovers the rules source loads from the
// shared entry point in place of its own rule files (#1224): each rule
// in that file's rules block that has no spec yet. Rules the source's
// own files carried, with their activation, were imported first and win.
//
// The block records no `targets`, so a rule with no spec left cannot be
// told apart from one scoped to another reader of the file. It imports
// untargeted: a rule reaching more targets than before beats a rule
// dropped from every target by the next sync.
func importInlinedEntryPointRules(root, source string, cfg *config.Config) error {
	return importer{}.importInlinedEntryPointRules(root, source, cfg)
}

func (im importer) importInlinedEntryPointRules(root, source string, cfg *config.Config) error {
	files := im.files
	if adapters.EntryPointRuleInliner(cfg, source) == "" {
		return nil
	}
	name := adapters.RootInstructionsPath(cfg, source)
	data, err := im.readEntryFile(root, filepath.Join(root, name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", name, err)
	}
	if !strings.Contains(string(data), adapters.RulesStartMarker) {
		return nil
	}
	specs := map[string]bool{}
	mapped := *cfg
	mapped.Sources = im.importMappedSources(root, cfg.Sources)
	_, stderr := im.streams()
	layers, err := resolveLayersWithBuiltins(root, &mapped, im.builtins, stderr)
	if err != nil {
		return err
	}
	if b, err := spec.LoadLayeredWithAccess(layers, files); err == nil {
		for _, r := range b.Rules {
			specs[r.Name] = true
		}
	}
	dstDir := im.importSourcePath(root, cfg.Sources.Rules)
	count := 0
	for _, c := range generatedBlockRules(reduceToGeneratedRules(string(data))) {
		path := filepath.Join(dstDir, c.slug+".md")
		if specs[c.slug] || projectfs.FileExists(path) {
			continue
		}
		if err := im.importMkdirAll(filepath.Dir(path)); err != nil {
			return fmt.Errorf("%s: %w", filepath.Dir(path), err)
		}
		if err := im.writeRuleMeta(path, c.slug, c.description, c.globs, c.body); err != nil {
			return err
		}
		count++
	}
	if count > 0 && !files.IsPreview() {
		im.output().Summaryf("imported %d rule%s from %s, where %s reads them\n", count, english.Plural(count), name, source)
	}
	return nil
}

// generatedBlockRules returns one rule per `###` child of the wrapper
// headings in block, the inner text of the rules block sync appends to
// an entry point.
func generatedBlockRules(block string) []mergedH3Child {
	_, sections := splitH2Sections(block)
	var out []mergedH3Child
	for _, s := range sections {
		if !mergedDocWrapperHeadings[s.slug] {
			continue
		}
		children, _ := unwrapMergedH3Children(s.body, map[string]int{})
		out = append(out, children...)
	}
	return out
}
