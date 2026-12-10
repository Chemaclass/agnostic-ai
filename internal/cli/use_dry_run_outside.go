package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/english"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
)

// planMemorySeed is what importMemory does for a seed into an empty
// store, in its order and without writing: the info/exclude pattern its
// store check adds, or "", and the facts it copies. ok is false when the
// store already holds a Markdown file, so the seed does nothing. here is
// the folder whose repository the store check asks about.
func planMemorySeed(source, target, label, here string) (pattern string, plan memoryImportPlan, ok bool, err error) {
	if hasMarkdownFile(target) {
		return "", memoryImportPlan{}, false, nil
	}
	if target, err = effectiveMemoryPath(target); err != nil {
		return "", memoryImportPlan{}, false, err
	}
	if pattern, _, err = storeGitExclusion(target, here); err != nil {
		return "", memoryImportPlan{}, false, err
	}
	if plan, err = planMemoryImport(source, target, label, memoryImportPick{}); err != nil {
		return pattern, plan, true, err
	}
	if label == memorySourceCheckout || label == memorySourceRepo {
		handled := importedFacts(target)
		plan.copies = slices.DeleteFunc(plan.copies, func(fact memoryCopy) bool {
			return handled[label+"/"+fact.recordName()]
		})
	}
	return pattern, plan, true, nil
}

// planPersonalMemorySeeds lists the personal memory seed the real sync
// makes, and the info/exclude line its store check adds, asked of the
// helpers the sync calls (preparePersonalMemorySync, then what
// runMemorySeeds and guardStoreFromGit check) for the project itself,
// without writing. A store in the project is named from its root, one
// elsewhere by its full path.
func planPersonalMemorySeeds(project string, cfg *config.Config) []string {
	adapters.TakeMemorySeeds()
	preparePersonalMemorySync(project, cfg)
	var lines []string
	for _, seed := range adapters.TakeMemorySeeds() {
		lines = append(lines, planSeedLines(project, seed)...)
	}
	return lines
}

// planSeedLines lists what runMemorySeeds does for seed, without writing.
func planSeedLines(project string, seed adapters.MemorySeed) []string {
	if info, err := os.Stat(seed.From); err != nil || !info.IsDir() {
		return nil
	}
	var lines []string
	pattern, plan, ok, err := planMemorySeed(seed.From, seed.To, seed.Target, project)
	if pattern != "" {
		lines = append(lines, fmt.Sprintf("add %s to .git/info/exclude", pattern))
	}
	if err == nil && ok && len(plan.copies) > 0 {
		lines = append(lines, fmt.Sprintf("seed personal memory in %s with %d fact%s", projectName(project, seed.To), len(plan.copies), english.Plural(len(plan.copies))))
	}
	return lines
}

// planSkippedWrites lists the writes outside the project the pass in the
// preview copy left alone, in the words of the plan's other lines.
func planSkippedWrites(project string, skipped []adapters.SkippedWrite) []string {
	var lines []string
	for _, w := range skipped {
		switch {
		case w.Seed != nil:
			lines = append(lines, planSeedLines(project, *w.Seed)...)
		case w.Pattern != "":
			lines = append(lines, fmt.Sprintf("add %s to %s", w.Pattern, gitFileName(project, w.Path)))
		default:
			verb := "change"
			if _, err := os.Lstat(w.Path); err != nil {
				verb = "create"
			}
			lines = append(lines, verb+" "+gitFileName(project, w.Path))
		}
	}
	return lines
}

// gitFileName names path as the plan's other lines do: a file of the
// project's own Git folder from .git, any other by projectName.
func gitFileName(project, path string) string {
	own := filepath.Join(project, ".git")
	if real, err := filepath.EvalSymlinks(own); err == nil {
		own = real
	}
	if real, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		path = filepath.Join(real, filepath.Base(path))
	}
	if rel, ok := filealias.PathBelow(own, path); ok && rel != "." {
		return filepath.ToSlash(filepath.Join(".git", rel))
	}
	return projectName(project, path)
}

// projectName names path from the project root when it is inside it.
func projectName(project, path string) string {
	if rel, ok := filealias.PathBelow(project, path); ok && rel != "." {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(path)
}

// planGitExclusions lists the patterns ExcludeFromGit would add to the
// info/exclude of the project's checkout, each decided as that write
// decides it: nothing outside a checkout, nothing for a line already
// there.
func planGitExclusions(project string, patterns []string) []string {
	path, ok := adapters.GitExcludePathIn(project)
	if !ok {
		return nil
	}
	data, _ := os.ReadFile(path)
	var lines []string
	for _, pattern := range patterns {
		if _, changed := adapters.WithGitExclusion(data, pattern); changed {
			lines = append(lines, fmt.Sprintf("add %s to .git/info/exclude", pattern))
		}
	}
	return lines
}
